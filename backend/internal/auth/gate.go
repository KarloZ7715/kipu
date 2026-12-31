package auth

import (
	"context"
	"errors"
	"time"
)

const (
	// defaultMaxVerifications bounds Argon2id memory on login and password
	// setup to 4 x 19 MiB = 76 MiB, which fits a 2 GB server.
	defaultMaxVerifications = 4
	defaultVerifyWait       = 500 * time.Millisecond
)

// ErrLoginBusy is returned when no password hashing slot frees up in time.
var ErrLoginBusy = errors.New("auth: too many logins in progress")

// PasswordGate bounds how many Argon2id computations run at once, so a burst of
// requests cannot exhaust the server's memory.
type PasswordGate struct {
	slots  chan struct{}
	wait   time.Duration
	verify func(password, encoded string) (bool, error)
}

// NewPasswordGate allows slots concurrent computations and makes further callers
// wait up to wait for a slot. A zero slots or wait, or a nil verify, selects the
// default: 4 slots, 500ms, and VerifyPassword.
func NewPasswordGate(slots int, wait time.Duration, verify func(password, encoded string) (bool, error)) *PasswordGate {
	if slots <= 0 {
		slots = defaultMaxVerifications
	}
	if wait <= 0 {
		wait = defaultVerifyWait
	}
	if verify == nil {
		verify = VerifyPassword
	}
	return &PasswordGate{slots: make(chan struct{}, slots), wait: wait, verify: verify}
}

// Do runs fn once a slot is free and holds the slot until fn returns. It returns
// ErrLoginBusy, without running fn, when every slot stays taken.
func (g *PasswordGate) Do(ctx context.Context, fn func() error) error {
	timer := time.NewTimer(g.wait)
	defer timer.Stop()

	select {
	case g.slots <- struct{}{}:
	case <-timer.C:
		return ErrLoginBusy
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-g.slots }()

	return fn()
}

// Verify checks password against encoded under Do.
func (g *PasswordGate) Verify(ctx context.Context, password, encoded string) (ok bool, err error) {
	err = g.Do(ctx, func() error {
		ok, err = g.verify(password, encoded)
		return err
	})
	return ok, err
}

// Hash is HashPassword under Do.
func (g *PasswordGate) Hash(ctx context.Context, password string) (hash string, err error) {
	err = g.Do(ctx, func() error {
		hash, err = HashPassword(password)
		return err
	})
	return hash, err
}
