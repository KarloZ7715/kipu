package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPasswordGateReleasesSlots(t *testing.T) {
	var verify func() (bool, error)
	gate := NewPasswordGate(1, time.Minute, func(string, string) (bool, error) { return verify() })
	succeed := func() (bool, error) { return true, nil }

	t.Run("after a panic", func(t *testing.T) {
		verify = func() (bool, error) { panic("verify failed") }
		func() {
			defer func() { _ = recover() }()
			_, _ = gate.Verify(t.Context(), "password", "hash")
		}()
		if got := len(gate.slots); got != 0 {
			t.Fatalf("%d slots are taken after a panic, want 0", got)
		}
	})

	t.Run("when a waiting caller is canceled", func(t *testing.T) {
		verify = succeed
		gate.slots <- struct{}{}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := gate.Verify(ctx, "password", "hash"); !errors.Is(err, context.Canceled) {
			t.Fatalf("Verify() error = %v, want context.Canceled", err)
		}
		<-gate.slots
		if ok, err := gate.Verify(t.Context(), "password", "hash"); !ok || err != nil {
			t.Fatalf("Verify() = %v, %v after a canceled wait", ok, err)
		}
	})
}

func TestPasswordGateDo(t *testing.T) {
	gate := NewPasswordGate(1, time.Millisecond, nil)
	failed := errors.New("failed")

	err := gate.Do(t.Context(), func() error {
		inner := gate.Do(t.Context(), func() error {
			t.Error("fn ran without a free slot")
			return nil
		})
		if !errors.Is(inner, ErrLoginBusy) {
			t.Errorf("Do() on a saturated gate = %v, want ErrLoginBusy", inner)
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("Do() error = %v, want the error of fn", err)
	}
	if got := len(gate.slots); got != 0 {
		t.Fatalf("%d slots are taken after an error, want 0", got)
	}
}

func TestPasswordGateHash(t *testing.T) {
	const password = "a-long-new-password"
	gate := NewPasswordGate(1, time.Millisecond, nil)

	hash, err := gate.Hash(t.Context(), password)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if ok, err := VerifyPassword(password, hash); !ok || err != nil {
		t.Fatalf("VerifyPassword() = %v, %v for the hash of Hash()", ok, err)
	}

	gate.slots <- struct{}{}
	if _, err := gate.Hash(t.Context(), password); !errors.Is(err, ErrLoginBusy) {
		t.Fatalf("Hash() on a saturated gate = %v, want ErrLoginBusy", err)
	}

	// A nil database shows that neither call gets as far as the lookup.
	err = CompletePasswordSetup(t.Context(), nil, gate, "ana@example.com", "token", password)
	if !errors.Is(err, ErrLoginBusy) {
		t.Errorf("CompletePasswordSetup() on a saturated gate = %v, want ErrLoginBusy", err)
	}
	err = CompletePasswordSetup(t.Context(), nil, gate, "ana@example.com", "token", "too-short")
	if !errors.Is(err, ErrPasswordLength) {
		t.Errorf("CompletePasswordSetup() with a short password = %v, want ErrPasswordLength", err)
	}
}

// A nil database shows that a PIN check waits for its slot before it takes a
// connection.
func TestPINChecksWaitForASlotBeforeTheDatabase(t *testing.T) {
	for range cap(pinGate.slots) {
		pinGate.slots <- struct{}{}
		defer func() { <-pinGate.slots }()
	}

	if _, err := SwitchByPIN(t.Context(), nil, uuid.New(), uuid.New(), "4821"); !errors.Is(err, ErrLoginBusy) {
		t.Errorf("SwitchByPIN() with every slot taken = %v, want ErrLoginBusy", err)
	}
	if _, err := ApproveByPIN(t.Context(), nil, uuid.New(), uuid.New(), "482159"); !errors.Is(err, ErrLoginBusy) {
		t.Errorf("ApproveByPIN() with every slot taken = %v, want ErrLoginBusy", err)
	}
}
