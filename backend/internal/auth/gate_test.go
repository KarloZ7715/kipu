package auth

import (
	"context"
	"errors"
	"testing"
	"time"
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
