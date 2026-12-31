package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// A trusted device is a computer that an owner or admin authorized, so that
// cashiers can log in on it with their PIN alone. Its browser holds a random
// token in a cookie, and the database keeps only the hash of that token.

const (
	// DeviceCookieName is the HTTP-only cookie carrying a trusted device's token.
	DeviceCookieName = "kipu_device"
	// DeviceLifetime is how long a device stays trusted after its last login.
	DeviceLifetime = 90 * 24 * time.Hour

	maxDeviceName        = 60
	deviceTokenBytes     = 32
	constraintDeviceName = "trusted_devices_active_name_key"
)

var (
	// ErrDeviceInvalid is returned for a token that does not identify a trusted
	// device: unknown, expired, or revoked. Load returns it for a session whose
	// device was revoked.
	ErrDeviceInvalid = errors.New("auth: device is not trusted")
	// ErrDeviceNotFound is returned when the tenant has no such device.
	ErrDeviceNotFound = errors.New("auth: device not found")
	// ErrDeviceAlreadyAuthorized is returned when authorizing a browser that is
	// already a trusted device of the business.
	ErrDeviceAlreadyAuthorized = errors.New("auth: this browser is already an authorized device")
	// ErrDeviceNameTaken is returned when another device that is not revoked has
	// the name.
	ErrDeviceNameTaken = errors.New("auth: device name already exists")
	// ErrInvalidDeviceName is returned when a device name is blank, too long, or
	// has control characters.
	ErrInvalidDeviceName = errors.New("auth: device name must have 1 to 60 characters")
	// ErrInvalidRegister is returned when the register of a device does not
	// exist in the business or is inactive.
	ErrInvalidRegister = errors.New("auth: cash register not found or inactive")
)

// DeviceStatus is what a device token amounts to.
type DeviceStatus string

// The statuses of InspectDevice.
const (
	DeviceNone       DeviceStatus = "none"
	DeviceAuthorized DeviceStatus = "authorized"
	DeviceExpired    DeviceStatus = "expired"
	DeviceRevoked    DeviceStatus = "revoked"
)

// DeviceSummary is a trusted device as a session or its login screen sees it.
type DeviceSummary struct {
	ID   uuid.UUID
	Name string
	// CashRegisterID is nil when the device has no register or it is inactive.
	CashRegisterID *uuid.UUID
}

// Device is a trusted device as its list shows it. It never carries the hash of
// its token.
type Device = store.ListTrustedDevicesRow

// DeviceInspection is what InspectDevice finds.
type DeviceInspection struct {
	Status DeviceStatus
	// The rest is only set when Status is DeviceAuthorized.
	TenantID     uuid.UUID
	BusinessName string
	Device       DeviceSummary
	Cashiers     []PINUser
}

// BusinessNameFunc returns the name of a business. tx is scoped to tenantID.
// The fiscal package resolves it, and it cannot be imported from here.
type BusinessNameFunc func(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (string, error)

// TrustedDevice is a device that may log cashiers in. Only ResolveDevice makes
// a valid one.
type TrustedDevice struct {
	tenantID uuid.UUID
	id       uuid.UUID
}

// ID identifies the device, to limit its login attempts.
func (d TrustedDevice) ID() uuid.UUID { return d.id }

// DeviceCookie says what a password login does with the device cookie it
// received.
type DeviceCookie int

const (
	// KeepDeviceCookie leaves it alone: there is none, or it belongs to another
	// business.
	KeepDeviceCookie DeviceCookie = iota
	// RenewDeviceCookie sends it again for another DeviceLifetime.
	RenewDeviceCookie
	// ClearDeviceCookie removes it, because it will never be trusted again.
	ClearDeviceCookie
)

func newDeviceToken() (token string, hash []byte) {
	raw := make([]byte, deviceTokenBytes)
	_, _ = rand.Read(raw) // It never fails.
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashDeviceToken(token)
}

// hashDeviceToken does not need a slow hash: a token has 256 random bits.
func hashDeviceToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// lookupDevice finds the tenant and device of token, whatever the state of the
// device. found is false without a token or when nobody has it.
func lookupDevice(ctx context.Context, db DB, token string) (row store.LookupTrustedDeviceRow, found bool, err error) {
	if token == "" {
		return row, false, nil
	}
	row, err = store.New(db).LookupTrustedDevice(ctx, hashDeviceToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("auth: lookup device: %w", err)
	}
	return row, true, nil
}

// getDevice returns a device of tenantID. found is false when it has none with
// that ID. tx must be scoped to tenantID.
func getDevice(ctx context.Context, tx pgx.Tx, tenantID, deviceID uuid.UUID) (row store.GetTrustedDeviceRow, found bool, err error) {
	row, err = store.New(tx).GetTrustedDevice(ctx, store.GetTrustedDeviceParams{TenantID: tenantID, ID: deviceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("auth: get device: %w", err)
	}
	return row, true, nil
}

func deviceSummary(row store.GetTrustedDeviceRow) DeviceSummary {
	return DeviceSummary{ID: row.ID, Name: row.Name, CashRegisterID: row.RegisterID}
}

// touchDevice slides the expiry of a device and returns it. ok is false when the
// device is no longer trusted. tx must be scoped to tenantID.
func touchDevice(ctx context.Context, tx pgx.Tx, tenantID, deviceID uuid.UUID) (summary DeviceSummary, ok bool, err error) {
	_, err = store.New(tx).TouchTrustedDevice(ctx, store.TouchTrustedDeviceParams{
		LifetimeSeconds: int64(DeviceLifetime.Seconds()), TenantID: tenantID, ID: deviceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return DeviceSummary{}, false, nil
	}
	if err != nil {
		return DeviceSummary{}, false, fmt.Errorf("auth: touch device: %w", err)
	}
	row, found, err := getDevice(ctx, tx, tenantID, deviceID)
	if err != nil || !found {
		return DeviceSummary{}, false, err
	}
	return deviceSummary(row), true, nil
}

// InspectDevice tells the login screen what token is worth, and who can log in
// with it. It changes nothing. It returns ErrTenantSuspended for a trusted
// device of a suspended business.
func InspectDevice(ctx context.Context, db DB, token string, businessName BusinessNameFunc) (DeviceInspection, error) {
	none := DeviceInspection{Status: DeviceNone}
	found, ok, err := lookupDevice(ctx, db, token)
	if err != nil || !ok {
		return none, err
	}

	out := none
	err = database.WithTenant(ctx, db, found.TenantID, func(tx pgx.Tx) error {
		row, ok, err := getDevice(ctx, tx, found.TenantID, found.DeviceID)
		if err != nil || !ok {
			return err
		}
		switch {
		case row.Revoked:
			out.Status = DeviceRevoked
			return nil
		case row.Expired:
			out.Status = DeviceExpired
			return nil
		case row.TenantStatus != tenantStatusActive:
			return ErrTenantSuspended
		}

		name, err := businessName(ctx, tx, found.TenantID)
		if err != nil {
			return fmt.Errorf("auth: get business name: %w", err)
		}
		cashiers, err := ListPINUsers(ctx, tx, found.TenantID)
		if err != nil {
			return err
		}
		out = DeviceInspection{
			Status: DeviceAuthorized, TenantID: found.TenantID, BusinessName: name,
			Device: deviceSummary(row), Cashiers: cashiers,
		}
		return nil
	})
	if err != nil {
		return none, err
	}
	return out, nil
}

// ResolveDevice returns the trusted device of token, to log a cashier in with
// DevicePINLogin. It returns ErrDeviceInvalid or ErrTenantSuspended.
func ResolveDevice(ctx context.Context, db DB, token string) (TrustedDevice, error) {
	found, ok, err := lookupDevice(ctx, db, token)
	if err != nil {
		return TrustedDevice{}, err
	}
	if !ok {
		return TrustedDevice{}, ErrDeviceInvalid
	}

	err = database.WithTenant(ctx, db, found.TenantID, func(tx pgx.Tx) error {
		row, ok, err := getDevice(ctx, tx, found.TenantID, found.DeviceID)
		switch {
		case err != nil:
			return err
		case !ok || row.Revoked || row.Expired:
			return ErrDeviceInvalid
		case row.TenantStatus != tenantStatusActive:
			return ErrTenantSuspended
		}
		return nil
	})
	if err != nil {
		return TrustedDevice{}, err
	}
	return TrustedDevice{tenantID: found.TenantID, id: found.DeviceID}, nil
}

// DevicePINLogin verifies the PIN of a cashier of the device's business and
// returns their Principal, bound to the device, whose expiry slides. The PIN
// attempts are counted and locked as in SwitchByPIN. It returns ErrInvalidPIN,
// ErrPINLocked, ErrLoginBusy, ErrTenantSuspended, or ErrDeviceInvalid when the
// device stopped being trusted meanwhile.
func DevicePINLogin(ctx context.Context, db DB, device TrustedDevice, cashierID uuid.UUID, pin string) (Principal, error) {
	checked, err := checkPIN(ctx, db, device.tenantID, cashierID, pin, RoleCashier)
	if err != nil {
		return Principal{}, err
	}

	p, err := Load(ctx, db, device.tenantID, checked.UserID, uuid.Nil)
	if errors.Is(err, ErrInvalidCredentials) {
		return Principal{}, ErrInvalidPIN
	}
	if err != nil {
		return Principal{}, err
	}
	// The user changed after their PIN was checked, which closes their sessions.
	if p.Role != RoleCashier || p.SessionVersion != checked.SessionVersion {
		return Principal{}, ErrInvalidPIN
	}

	err = database.WithTenant(ctx, db, device.tenantID, func(tx pgx.Tx) error {
		summary, ok, err := touchDevice(ctx, tx, device.tenantID, device.id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrDeviceInvalid
		}
		p.Device = &summary
		return nil
	})
	if err != nil {
		return Principal{}, err
	}
	return p, nil
}

// ResumeDevice is for a password login of tenantID that carries the device token
// token. It returns the device to bind the session to, or nil, and what to do
// with the cookie. A token of another business is left alone, so that an owner
// can log in on a computer that trusts someone else's.
func ResumeDevice(ctx context.Context, db DB, tenantID uuid.UUID, token string) (*DeviceSummary, DeviceCookie, error) {
	if token == "" {
		return nil, KeepDeviceCookie, nil
	}
	found, ok, err := lookupDevice(ctx, db, token)
	if err != nil {
		return nil, KeepDeviceCookie, err
	}
	if !ok {
		return nil, ClearDeviceCookie, nil
	}
	if found.TenantID != tenantID {
		return nil, KeepDeviceCookie, nil
	}

	var device *DeviceSummary
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		summary, ok, err := touchDevice(ctx, tx, tenantID, found.DeviceID)
		if ok {
			device = &summary
		}
		return err
	})
	if err != nil {
		return nil, KeepDeviceCookie, err
	}
	if device == nil {
		return nil, ClearDeviceCookie, nil
	}
	return device, RenewDeviceCookie, nil
}

// AuthorizeDevice makes the browser of p a trusted device and returns it with
// its token, which is only available here. currentToken is the device cookie the
// browser already has, if any. An expired device of the business that this token
// identifies, or that has the name, is revoked and so replaced. A device of
// another business stays as it is. It returns ErrInvalidDeviceName, ErrInvalidRegister,
// ErrDeviceAlreadyAuthorized, or ErrDeviceNameTaken.
func AuthorizeDevice(ctx context.Context, db DB, p Principal, name string, cashRegisterID *uuid.UUID, currentToken string) (Device, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxDeviceName ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return Device{}, "", ErrInvalidDeviceName
	}

	current, hasCurrent, err := lookupDevice(ctx, db, currentToken)
	if err != nil {
		return Device{}, "", err
	}

	token, hash := newDeviceToken()
	var device Device
	err = database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if cashRegisterID != nil {
			register, err := q.GetCashRegister(ctx, store.GetCashRegisterParams{TenantID: p.TenantID, ID: *cashRegisterID})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidRegister
			}
			if err != nil {
				return fmt.Errorf("auth: get cash register: %w", err)
			}
			if !register.IsActive {
				return ErrInvalidRegister
			}
		}

		if hasCurrent && current.TenantID == p.TenantID {
			row, ok, err := getDevice(ctx, tx, p.TenantID, current.DeviceID)
			if err != nil {
				return err
			}
			switch {
			case !ok || row.Revoked:
			case !row.Expired:
				return ErrDeviceAlreadyAuthorized
			default:
				// This browser's expired device is replaced, whatever its name.
				if _, err := q.RevokeTrustedDevice(ctx, store.RevokeTrustedDeviceParams{
					RevokedBy: p.UserID, TenantID: p.TenantID, ID: row.ID,
				}); err != nil {
					return fmt.Errorf("auth: revoke expired device: %w", err)
				}
			}
		}

		// A browser that lost its expired cookie, for example on a password
		// login, can only be recognized by the name it asks for again.
		if err := q.RevokeExpiredDevicesNamed(ctx, store.RevokeExpiredDevicesNamedParams{
			RevokedBy: p.UserID, TenantID: p.TenantID, Name: name,
		}); err != nil {
			return fmt.Errorf("auth: revoke expired namesake: %w", err)
		}

		id, err := q.CreateTrustedDevice(ctx, store.CreateTrustedDeviceParams{
			TenantID: p.TenantID, Name: name, CashRegisterID: cashRegisterID, TokenHash: hash,
			CreatedBy: p.UserID, LifetimeSeconds: int64(DeviceLifetime.Seconds()),
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == constraintDeviceName {
				return ErrDeviceNameTaken
			}
			return fmt.Errorf("auth: create device: %w", err)
		}

		rows, err := q.ListTrustedDevices(ctx, store.ListTrustedDevicesParams{
			TenantID: p.TenantID, DeviceID: &id, CurrentID: &id,
		})
		if err != nil {
			return fmt.Errorf("auth: load device: %w", err)
		}
		if len(rows) != 1 {
			return errors.New("auth: created device not found")
		}
		device = rows[0]
		return nil
	})
	if err != nil {
		return Device{}, "", err
	}
	return device, token, nil
}

// ListDevices returns the devices of tenantID, newest first. currentDeviceID,
// the one the caller's session is bound to, is marked in the list.
func ListDevices(ctx context.Context, db database.Beginner, tenantID uuid.UUID, currentDeviceID *uuid.UUID) ([]Device, error) {
	var devices []Device
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		devices, err = store.New(tx).ListTrustedDevices(ctx, store.ListTrustedDevicesParams{
			TenantID: tenantID, CurrentID: currentDeviceID,
		})
		if err != nil {
			return fmt.Errorf("auth: list devices: %w", err)
		}
		return nil
	})
	return devices, err
}

// RevokeDevice stops trusting a device of p's business, which ends the sessions
// bound to it. Revoking it again changes nothing.
func RevokeDevice(ctx context.Context, db database.Beginner, p Principal, deviceID uuid.UUID) error {
	return database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		revoked, err := store.New(tx).RevokeTrustedDevice(ctx, store.RevokeTrustedDeviceParams{
			RevokedBy: p.UserID, TenantID: p.TenantID, ID: deviceID,
		})
		if err != nil {
			return fmt.Errorf("auth: revoke device: %w", err)
		}
		if revoked == 1 {
			return nil
		}
		_, ok, err := getDevice(ctx, tx, p.TenantID, deviceID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrDeviceNotFound
		}
		return nil
	})
}
