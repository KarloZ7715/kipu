package cash

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func TestRegisterInputNormalize(t *testing.T) {
	in := RegisterInput{Code: " caja-2 ", Name: "  Mostrador "}
	if err := in.normalize(); err != nil || in.Code != "CAJA-2" || in.Name != "Mostrador" {
		t.Fatalf("normalize() = %+v, %v; want CAJA-2 and Mostrador", in, err)
	}

	for name, tt := range map[string]struct {
		in    RegisterInput
		field string
	}{
		"blank code":        {RegisterInput{Code: " ", Name: "A"}, "code"},
		"long code":         {RegisterInput{Code: "ABCDEFGHIJK", Name: "A"}, "code"},
		"code with a space": {RegisterInput{Code: "CAJA 1", Name: "A"}, "code"},
		"blank name":        {RegisterInput{Code: "A", Name: " "}, "name"},
		"long name":         {RegisterInput{Code: "A", Name: strings.Repeat("ñ", 61)}, "name"},
		"NUL in name":       {RegisterInput{Code: "A", Name: "a\x00b"}, "name"},
		"invalid UTF-8":     {RegisterInput{Code: "A", Name: "a\xff"}, "name"},
	} {
		t.Run(name, func(t *testing.T) {
			var ve *ValidationError
			if err := tt.in.normalize(); !errors.As(err, &ve) || ve.Field != tt.field {
				t.Fatalf("error = %v, want one at %s", err, tt.field)
			}
		})
	}
}

func TestOpenSessionRejectsBeforeTouchingTheDatabase(t *testing.T) {
	// A nil database proves both checks run before any query.
	if _, err := OpenSession(t.Context(), nil, uuid.New(), 0); !errors.Is(err, ErrNoPrincipal) {
		t.Errorf("error = %v, want ErrNoPrincipal", err)
	}
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{TenantID: uuid.New(), UserID: uuid.New()})
	for _, amount := range []int64{-1, MaxOpeningCashCents + 1} {
		var ve *ValidationError
		if _, err := OpenSession(ctx, nil, uuid.New(), amount); !errors.As(err, &ve) || ve.Field != "opening_cash_cents" {
			t.Errorf("OpenSession(%d) error = %v, want one at opening_cash_cents", amount, err)
		}
	}
}

func TestWithdrawRejectsBeforeCheckingThePIN(t *testing.T) {
	// A nil database proves that these checks run before any query.
	valid := Withdrawal{ID: uuid.New(), AmountCents: 1, Reason: "Bank", Approval: &SupervisorPIN{UserID: uuid.New(), PIN: "482159"}}
	if _, err := Withdraw(t.Context(), nil, uuid.New(), valid); !errors.Is(err, ErrNoPrincipal) {
		t.Errorf("error = %v, want ErrNoPrincipal", err)
	}

	ctx := auth.WithPrincipal(t.Context(), auth.Principal{TenantID: uuid.New(), UserID: uuid.New(), Role: auth.RoleCashier})
	unapproved := valid
	unapproved.Approval = nil
	if _, err := Withdraw(ctx, nil, uuid.New(), unapproved); !errors.Is(err, ErrApprovalRequired) {
		t.Errorf("error = %v, want ErrApprovalRequired", err)
	}

	for name, tt := range map[string]struct {
		change func(*Withdrawal)
		field  string
	}{
		"nil ID":          {func(w *Withdrawal) { w.ID = uuid.Nil }, "id"},
		"zero amount":     {func(w *Withdrawal) { w.AmountCents = 0 }, "amount_cents"},
		"negative amount": {func(w *Withdrawal) { w.AmountCents = -1 }, "amount_cents"},
		"huge amount":     {func(w *Withdrawal) { w.AmountCents = MaxWithdrawalCents + 1 }, "amount_cents"},
		"blank reason":    {func(w *Withdrawal) { w.Reason = " " }, "reason"},
		"long reason":     {func(w *Withdrawal) { w.Reason = strings.Repeat("ñ", maxReasonLength+1) }, "reason"},
		"NUL in reason":   {func(w *Withdrawal) { w.Reason = "a\x00b" }, "reason"},
	} {
		t.Run(name, func(t *testing.T) {
			in := valid
			tt.change(&in)
			var ve *ValidationError
			if _, err := Withdraw(ctx, nil, uuid.New(), in); !errors.As(err, &ve) || ve.Field != tt.field {
				t.Fatalf("error = %v, want one at %s", err, tt.field)
			}
		})
	}
}
