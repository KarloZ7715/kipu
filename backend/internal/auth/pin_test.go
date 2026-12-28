package auth

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestIsGuessable(t *testing.T) {
	for _, pin := range []string{
		"000000", "111111", "999999",
		"012345", "123456", "234567", "345678", "456789",
		"987654", "876543", "765432", "654321", "543210",
	} {
		if !isGuessable(pin) {
			t.Errorf("isGuessable(%q) = false, want true", pin)
		}
	}
	for _, pin := range []string{"482159", "111112", "211111", "123457", "023456", "654320", "121212", "135791", "890123"} {
		if isGuessable(pin) {
			t.Errorf("isGuessable(%q) = true, want false", pin)
		}
	}
}

func TestAssignPINRejectsByRole(t *testing.T) {
	for _, tt := range []struct {
		role, pin string
		want      error
	}{
		{RoleOwner, "48215", ErrInvalidPINFormat},
		{RoleAdmin, "4821590", ErrInvalidPINFormat},
		{RoleOwner, "000000", ErrGuessablePIN},
		{RoleAdmin, "123456", ErrGuessablePIN},
		{RoleCashier, "123", ErrInvalidPINFormat},
		{RoleWarehouse, "482159", ErrPINNotAllowed},
	} {
		// A nil transaction proves that nothing is stored.
		if err := AssignPIN(t.Context(), nil, uuid.New(), uuid.New(), tt.role, tt.pin); !errors.Is(err, tt.want) {
			t.Errorf("AssignPIN(%s, %q) error = %v, want %v", tt.role, tt.pin, err, tt.want)
		}
	}
}
