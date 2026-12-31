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

// pinGate bounds how many PIN checks run at once in the process. Each one holds
// a database connection while Argon2id runs, so without it a burst of PIN
// attempts could take the whole pool and keep owners from logging in.
var pinGate = NewPasswordGate(2, 500*time.Millisecond, nil)

var (
	// ErrInvalidPIN is returned for a wrong PIN, and also for a user who is
	// unknown, inactive, without a PIN, or in a role that the operation does not
	// accept, so callers cannot tell those cases apart.
	ErrInvalidPIN = errors.New("auth: invalid PIN")
	// ErrPINLocked is returned while a user's PIN is locked after too many
	// wrong attempts, even when the PIN is correct.
	ErrPINLocked = errors.New("auth: PIN locked after too many failed attempts")
	// ErrPINNotAllowed is returned when setting a PIN for a role that has none.
	ErrPINNotAllowed = errors.New("auth: this role cannot have a PIN")
	// ErrInvalidPINFormat is returned when a PIN is not 6 digits, or 4 to 6 for
	// a cashier.
	ErrInvalidPINFormat = errors.New("auth: PIN must be 6 digits, or 4 to 6 for a cashier")
	// ErrGuessablePIN is returned when a supervisor PIN repeats one digit or
	// counts up or down.
	ErrGuessablePIN = errors.New("auth: PIN is too easy to guess")
)

var (
	cashierPIN    = regexp.MustCompile(`^[0-9]{4,6}$`)
	supervisorPIN = regexp.MustCompile(`^[0-9]{6}$`)
)

// pinLockedError is ErrPINLocked with how long the lock still lasts.
type pinLockedError struct{ left time.Duration }

func (e pinLockedError) Error() string { return ErrPINLocked.Error() }

func (e pinLockedError) Unwrap() error { return ErrPINLocked }

// PINRetryAfter returns how long the PIN of an ErrPINLocked stays locked, or
// zero.
func PINRetryAfter(err error) time.Duration {
	var locked pinLockedError
	if errors.As(err, &locked) {
		return locked.left
	}
	return 0
}

// PINUser is an active user with a PIN.
type PINUser struct {
	UserID   uuid.UUID
	FullName string
}

// ListPINUsers returns the cashiers of tenantID the POS can switch to.
func ListPINUsers(ctx context.Context, db database.Beginner, tenantID uuid.UUID) ([]PINUser, error) {
	return listPINUsers(ctx, db, tenantID, RoleCashier)
}

// ListSupervisors returns the owners and admins of tenantID who can approve an
// operation with ApproveByPIN.
func ListSupervisors(ctx context.Context, db database.Beginner, tenantID uuid.UUID) ([]PINUser, error) {
	return listPINUsers(ctx, db, tenantID, RoleOwner, RoleAdmin)
}

func listPINUsers(ctx context.Context, db database.Beginner, tenantID uuid.UUID, roles ...string) ([]PINUser, error) {
	var users []PINUser
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		rows, err := store.New(tx).ListPINUsers(ctx, store.ListPINUsersParams{TenantID: tenantID, Roles: roles})
		if err != nil {
			return fmt.Errorf("auth: list PIN users: %w", err)
		}
		users = make([]PINUser, 0, len(rows))
		for _, r := range rows {
			users = append(users, PINUser(r))
		}
		return nil
	})
	return users, err
}

// SetPIN sets the PIN of the authenticated user after re-checking their
// password, and clears any lockout.
func SetPIN(ctx context.Context, db database.Beginner, p Principal, currentPassword, pin string) error {
	return database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		// The lock keeps the role, which decides the PIN format, from changing.
		row, err := store.New(tx).GetPINCandidateForUpdate(ctx, store.GetPINCandidateForUpdateParams{TenantID: p.TenantID, ID: p.UserID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCredentials
			}
			return fmt.Errorf("auth: get user: %w", err)
		}

		match, err := VerifyPassword(currentPassword, row.PasswordHash)
		if err != nil {
			return fmt.Errorf("auth: verify password: %w", err)
		}
		if !match {
			return ErrInvalidCredentials
		}

		return AssignPIN(ctx, tx, p.TenantID, p.UserID, row.Role, pin)
	})
}

// AssignPIN sets the PIN of a user who has role, and clears any lockout. tx must
// be scoped to tenantID.
func AssignPIN(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, role, pin string) error {
	switch role {
	case RoleCashier:
		if !cashierPIN.MatchString(pin) {
			return ErrInvalidPINFormat
		}
	case RoleOwner, RoleAdmin:
		if !supervisorPIN.MatchString(pin) {
			return ErrInvalidPINFormat
		}
		if isGuessable(pin) {
			return ErrGuessablePIN
		}
	default:
		return ErrPINNotAllowed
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

// isGuessable reports whether pin repeats one digit, or counts up or down one by
// one, like 000000, 123456, or 987654.
func isGuessable(pin string) bool {
	step := int(pin[1]) - int(pin[0])
	if step < -1 || step > 1 {
		return false
	}
	for i := 2; i < len(pin); i++ {
		if int(pin[i])-int(pin[i-1]) != step {
			return false
		}
	}
	return true
}

// SwitchByPIN verifies the PIN of a cashier of tenantID and returns their
// Principal. tenantID must come from the current session, never from the
// request.
func SwitchByPIN(ctx context.Context, db database.Beginner, tenantID, cashierID uuid.UUID, pin string) (Principal, error) {
	return checkPIN(ctx, db, tenantID, cashierID, pin, RoleCashier)
}

// Approval proves that a supervisor entered their PIN. Only ApproveByPIN makes
// a valid one.
type Approval struct {
	tenantID       uuid.UUID
	supervisorID   uuid.UUID
	sessionVersion int32
}

// ApproveByPIN verifies the PIN of an owner or admin of tenantID without
// changing who is logged in. tenantID must come from the current session, never
// from the request.
//
// Call it before opening the transaction of the approved operation, so a
// rollback does not undo the count of wrong PINs, and call Approval.Confirm
// inside that transaction.
func ApproveByPIN(ctx context.Context, db database.Beginner, tenantID, supervisorID uuid.UUID, pin string) (Approval, error) {
	p, err := checkPIN(ctx, db, tenantID, supervisorID, pin, RoleOwner, RoleAdmin)
	if err != nil {
		return Approval{}, err
	}
	return Approval{tenantID: p.TenantID, supervisorID: p.UserID, sessionVersion: p.SessionVersion}, nil
}

// Confirm returns the supervisor to record as the approver, and keeps them from
// being demoted or deactivated until tx ends. It returns ErrInvalidPIN when that
// already happened, or when tx is scoped to another tenant.
func (a Approval) Confirm(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	id, err := store.New(tx).LockApprovingSupervisor(ctx, store.LockApprovingSupervisorParams{
		TenantID: a.tenantID, ID: a.supervisorID, SessionVersion: a.sessionVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrInvalidPIN
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("auth: confirm approval: %w", err)
	}
	return id, nil
}

// checkPIN verifies the PIN of userID, who must have one of roles, and returns
// their Principal. Wrong PINs are counted per user in a transaction of its own;
// after PINMaxAttempts in a row the PIN is locked for PINLockout, and a correct
// PIN resets the count. It returns ErrLoginBusy, without counting an attempt,
// when pinGate has no free slot.
func checkPIN(ctx context.Context, db database.Beginner, tenantID, userID uuid.UUID, pin string, roles ...string) (Principal, error) {
	if !cashierPIN.MatchString(pin) {
		return Principal{}, ErrInvalidPIN
	}

	var (
		p      Principal
		failed bool
	)
	// The slot comes first, so that waiting callers hold no connection.
	err := pinGate.Do(ctx, func() error {
		return database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
			q := store.New(tx)
			row, err := q.GetPINCandidateForUpdate(ctx, store.GetPINCandidateForUpdateParams{TenantID: tenantID, ID: userID})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					_, _ = VerifyPassword(pin, dummyHash)
					return ErrInvalidPIN
				}
				return fmt.Errorf("auth: get PIN candidate: %w", err)
			}

			if row.PinHash == nil || !row.IsActive || !HasRole(row.Role, roles...) {
				_, _ = VerifyPassword(pin, dummyHash)
				return ErrInvalidPIN
			}

			now := time.Now()
			if row.PinLockedUntil != nil && now.Before(*row.PinLockedUntil) {
				return pinLockedError{left: row.PinLockedUntil.Sub(now)}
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
	})
	if err != nil {
		return Principal{}, err
	}
	if failed {
		return Principal{}, ErrInvalidPIN
	}

	return p, nil
}
