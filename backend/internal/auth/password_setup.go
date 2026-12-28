package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// PasswordSetupLifetime is how long a one-time access can be used.
	PasswordSetupLifetime = 72 * time.Hour
	// MinPasswordLength and MaxPasswordLength bound a password, in characters.
	MinPasswordLength = 10
	MaxPasswordLength = 256
)

var (
	// ErrInvalidPasswordSetup is returned for an unknown email and for a wrong,
	// used, or expired access, so callers cannot tell those cases apart.
	ErrInvalidPasswordSetup = errors.New("auth: password setup access is not valid")
	// ErrNoPendingPasswordSetup is returned when renewing the access of a user
	// that does not exist, is inactive, or already has a password.
	ErrNoPendingPasswordSetup = errors.New("auth: no active user with that email is waiting to set a password")
	// ErrPasswordLength is returned when a new password is too short or too long.
	ErrPasswordLength = fmt.Errorf("auth: password must have %d to %d characters", MinPasswordLength, MaxPasswordLength)
)

// PasswordSetup is a one-time access to choose the first password. Token is
// only available here: the database keeps its hash.
type PasswordSetup struct {
	Token     string
	ExpiresAt time.Time
}

func newPasswordSetup() (setup PasswordSetup, hash []byte) {
	setup = PasswordSetup{Token: rand.Text(), ExpiresAt: time.Now().Add(PasswordSetupLifetime)}
	return setup, hashSetupToken(setup.Token)
}

// hashSetupToken does not need a slow hash: a token has at least 128 random bits.
func hashSetupToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CreateUserWithSetup adds a user who enters with email and password, without
// anyone knowing that password: it starts as a random value that is discarded,
// and the returned access lets the user choose theirs. tx must be scoped to
// tenantID.
func CreateUserWithSetup(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, fullName, role, email string) (uuid.UUID, PasswordSetup, error) {
	unknown, err := HashPassword(rand.Text())
	if err != nil {
		return uuid.Nil, PasswordSetup{}, err
	}

	q := store.New(tx)
	user, err := q.CreateUser(ctx, store.CreateUserParams{
		TenantID: tenantID, FullName: fullName, Role: role, PasswordHash: unknown,
	})
	if err != nil {
		return uuid.Nil, PasswordSetup{}, fmt.Errorf("auth: create user: %w", err)
	}
	if err := q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
		Email: email, TenantID: tenantID, UserID: user.ID,
	}); err != nil {
		return uuid.Nil, PasswordSetup{}, fmt.Errorf("auth: create identity: %w", err)
	}

	setup, hash := newPasswordSetup()
	if err := q.SetPasswordSetup(ctx, store.SetPasswordSetupParams{
		SetupHash: hash, ExpiresAt: setup.ExpiresAt, TenantID: tenantID, ID: user.ID,
	}); err != nil {
		return uuid.Nil, PasswordSetup{}, fmt.Errorf("auth: save password setup: %w", err)
	}
	return user.ID, setup, nil
}

// RenewPasswordSetup replaces the access of a user who has not set a password
// yet, for example because it expired. It never resets an existing password.
func RenewPasswordSetup(ctx context.Context, db DB, email string) (PasswordSetup, error) {
	identity, err := store.New(db).LookupAuthIdentity(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return PasswordSetup{}, ErrNoPendingPasswordSetup
	}
	if err != nil {
		return PasswordSetup{}, fmt.Errorf("auth: lookup identity: %w", err)
	}

	setup, hash := newPasswordSetup()
	err = database.WithTenant(ctx, db, identity.TenantID, func(tx pgx.Tx) error {
		renewed, err := store.New(tx).RenewPasswordSetup(ctx, store.RenewPasswordSetupParams{
			SetupHash: hash, ExpiresAt: setup.ExpiresAt, TenantID: identity.TenantID, ID: identity.UserID,
		})
		if err != nil {
			return fmt.Errorf("auth: renew password setup: %w", err)
		}
		if renewed == 0 {
			return ErrNoPendingPasswordSetup
		}
		return nil
	})
	if err != nil {
		return PasswordSetup{}, err
	}
	return setup, nil
}

// CompletePasswordSetup spends the access of email and sets its password.
func CompletePasswordSetup(ctx context.Context, db DB, email, token, password string) error {
	if n := utf8.RuneCountInString(password); n < MinPasswordLength || n > MaxPasswordLength {
		return ErrPasswordLength
	}
	// Hashed before the lookup, so an unknown email takes as long as a known one.
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	identity, err := store.New(db).LookupAuthIdentity(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidPasswordSetup
	}
	if err != nil {
		return fmt.Errorf("auth: lookup identity: %w", err)
	}

	return database.WithTenant(ctx, db, identity.TenantID, func(tx pgx.Tx) error {
		completed, err := store.New(tx).CompletePasswordSetup(ctx, store.CompletePasswordSetupParams{
			PasswordHash: hash, TenantID: identity.TenantID, ID: identity.UserID, SetupHash: hashSetupToken(token),
		})
		if err != nil {
			return fmt.Errorf("auth: complete password setup: %w", err)
		}
		if completed == 0 {
			return ErrInvalidPasswordSetup
		}
		return nil
	})
}
