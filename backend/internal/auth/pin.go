package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// PINMaxAttempts is how many wrong PINs in a row lock a user's PIN.
	PINMaxAttempts = 5
	// PINLockout is how long a locked PIN stays locked.
	PINLockout = 15 * time.Minute
)

var (
	// ErrInvalidPIN is returned for a wrong PIN, and also for an unknown,
	// inactive, or non-cashier user or one without a PIN, so callers cannot
	// tell those cases apart.
	ErrInvalidPIN = errors.New("auth: invalid PIN")
	// ErrPINLocked is returned while a user's PIN is locked after too many
	// wrong attempts, even when the PIN is correct.
	ErrPINLocked = errors.New("auth: PIN locked after too many failed attempts")
	// ErrPINNotAllowed is returned when a non-cashier tries to set a PIN.
	ErrPINNotAllowed = errors.New("auth: only cashiers can use a PIN")
	// ErrInvalidPINFormat is returned when a PIN is not 4 to 6 digits.
	ErrInvalidPINFormat = errors.New("auth: PIN must be 4 to 6 digits")
)

var pinPattern = regexp.MustCompile(`^[0-9]{4,6}$`)

// PINUser is a cashier the POS can switch to.
type PINUser struct {
	UserID   uuid.UUID
	FullName string
}

// ListPINUsers returns the tenant's active cashiers that have a PIN set.
func ListPINUsers(ctx context.Context, db DB, tenantID uuid.UUID) ([]PINUser, error) {
	var users []PINUser
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		rows, err := store.New(tx).ListPINUsers(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("auth: list PIN users: %w", err)
		}
		users = make([]PINUser, 0, len(rows))
		for _, r := range rows {
			users = append(users, PINUser{UserID: r.UserID, FullName: r.FullName})
		}
		return nil
	})
	return users, err
}

// SetPIN sets the PIN of the authenticated user after re-checking their
// password, and clears any lockout. Only cashiers can have a PIN.
func SetPIN(ctx context.Context, db DB, p Principal, currentPassword, pin string) error {
	if !pinPattern.MatchString(pin) {
		return ErrInvalidPINFormat
	}

	return database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetPrincipal(ctx, store.GetPrincipalParams{TenantID: p.TenantID, ID: p.UserID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCredentials
			}
			return fmt.Errorf("auth: get principal: %w", err)
		}

		match, err := VerifyPassword(currentPassword, row.PasswordHash)
		if err != nil {
			return fmt.Errorf("auth: verify password: %w", err)
		}
		if !match {
			return ErrInvalidCredentials
		}
		if row.Role != RoleCashier {
			return ErrPINNotAllowed
		}

		return AssignPIN(ctx, tx, p.TenantID, p.UserID, pin)
	})
}

// AssignPIN sets the PIN of a user and clears any lockout. The caller checks
// that the user is a cashier. tx must be scoped to tenantID.
func AssignPIN(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, pin string) error {
	if !pinPattern.MatchString(pin) {
		return ErrInvalidPINFormat
	}
	hash, err := HashPassword(pin)
	if err != nil {
		return fmt.Errorf("auth: hash PIN: %w", err)
	}
	if err := store.New(tx).SetUserPIN(ctx, store.SetUserPINParams{PinHash: &hash, TenantID: tenantID, ID: userID}); err != nil {
		return fmt.Errorf("auth: set PIN: %w", err)
	}
	return nil
}

// SwitchByPIN verifies the PIN of userID inside tenantID and returns that
// user's Principal. tenantID must come from the current session, never from
// the request. Wrong PINs are counted per user; after PINMaxAttempts in a row
// the PIN is locked for PINLockout, and a correct PIN resets the count.
func SwitchByPIN(ctx context.Context, db DB, tenantID, userID uuid.UUID, pin string) (Principal, error) {
	if !pinPattern.MatchString(pin) {
		return Principal{}, ErrInvalidPIN
	}

	var (
		p      Principal
		failed bool
	)
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetPINCandidateForUpdate(ctx, store.GetPINCandidateForUpdateParams{TenantID: tenantID, ID: userID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				_, _ = VerifyPassword(pin, dummyHash)
				return ErrInvalidPIN
			}
			return fmt.Errorf("auth: get PIN candidate: %w", err)
		}

		if row.PinHash == nil || !row.IsActive || row.Role != RoleCashier {
			_, _ = VerifyPassword(pin, dummyHash)
			return ErrInvalidPIN
		}

		now := time.Now()
		if row.PinLockedUntil != nil && now.Before(*row.PinLockedUntil) {
			return ErrPINLocked
		}

		match, err := VerifyPassword(pin, *row.PinHash)
		if err != nil {
			return fmt.Errorf("auth: verify PIN: %w", err)
		}

		if !match {
			attempts := row.PinFailedAttempts
			if row.PinLockedUntil != nil {
				// The previous lockout has expired; start counting again.
				attempts = 0
			}
			attempts++

			var lockedUntil *time.Time
			if attempts >= PINMaxAttempts {
				until := now.Add(PINLockout)
				lockedUntil = &until
			}
			if err := q.SetPINAttempts(ctx, store.SetPINAttemptsParams{
				FailedAttempts: attempts, LockedUntil: lockedUntil, TenantID: tenantID, ID: userID,
			}); err != nil {
				return fmt.Errorf("auth: record failed PIN: %w", err)
			}
			// Commit the attempt count; the caller still gets ErrInvalidPIN.
			failed = true
			return nil
		}

		if row.PinFailedAttempts != 0 || row.PinLockedUntil != nil {
			if err := q.SetPINAttempts(ctx, store.SetPINAttemptsParams{TenantID: tenantID, ID: userID}); err != nil {
				return fmt.Errorf("auth: reset PIN attempts: %w", err)
			}
		}

		p = Principal{
			TenantID: tenantID, UserID: row.UserID, FullName: row.FullName, Role: row.Role,
			SessionVersion: row.SessionVersion,
		}
		return nil
	})
	if err != nil {
		return Principal{}, err
	}
	if failed {
		return Principal{}, ErrInvalidPIN
	}

	return p, nil
}
