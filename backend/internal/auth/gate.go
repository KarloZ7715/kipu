package auth

import (
	"context"
	"errors"
	"time"
)

const (
	// defaultMaxVerifications bounds Argon2id memory on login to
	// 4 x 19 MiB = 76 MiB, which fits a 2 GB server.
	defaultMaxVerifications = 4
	defaultVerifyWait       = 500 * time.Millisecond
)

// ErrLoginBusy is returned when no password verification slot frees up in time.
var ErrLoginBusy = errors.New("auth: too many logins in progress")

// PasswordGate bounds how many password verifications run at once, so a burst
// of logins cannot exhaust the server's memory.
type PasswordGate struct {
	slots  chan struct{}
	wait   time.Duration
	verify func(password, encoded string) (bool, error)
}

// NewPasswordGate allows slots concurrent verifications and makes further callers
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

// Verify checks password against encoded once a slot is free. It returns
// ErrLoginBusy, without verifying, when every slot stays taken.
func (g *PasswordGate) Verify(ctx context.Context, password, encoded string) (bool, error) {
	timer := time.NewTimer(g.wait)
	defer timer.Stop()

	select {
	case g.slots <- struct{}{}:
	case <-timer.C:
		return false, ErrLoginBusy
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-g.slots }()

	return g.verify(password, encoded)
}
