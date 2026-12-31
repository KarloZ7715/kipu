package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
)

func newOwner(ctx context.Context, t *testing.T, tx pgx.Tx) (email string, business signup.Business) {
	t.Helper()
	dv := int16(8)
	email = "owner-" + uuid.NewString() + "@example.com"
	business, err := signup.CreateBusiness(ctx, tx, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType: "nit", DocumentNumber: "900123456", VerificationDigit: &dv,
			LegalName: "Droguería Prueba SAS", TaxRegime: "no_responsable",
		},
		OwnerName: "Ana Gómez", OwnerEmail: email,
	})
	if err != nil {
		t.Fatalf("CreateBusiness() error = %v", err)
	}
	return email, business
}

func execAs(ctx context.Context, t *testing.T, tx pgx.Tx, tenantID uuid.UUID, sql string, args ...any) {
	t.Helper()
	if err := database.WithTenant(ctx, tx, tenantID, func(sub pgx.Tx) error {
		_, err := sub.Exec(ctx, sql, args...)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

// TestPasswordSetupWaitsForAPasswordSlot needs no database: a setup that cannot
// hash is turned away before the access is looked up.
func TestPasswordSetupWaitsForAPasswordSlot(t *testing.T) {
	gate := auth.NewPasswordGate(1, time.Millisecond, nil)
	h := httpapi.New(nil, auth.NewSessionManager(scs.New().Store, true), httpapi.WithPasswordGate(gate))
	body := map[string]string{"email": "ana@example.com", "token": "token", "password": "a-long-new-password"}

	if err := gate.Do(t.Context(), func() error {
		rec := doJSON(t, h, http.MethodPost, "/auth/password-setup", body, nil, nil)
		wantStatus(t, rec, http.StatusServiceUnavailable)
		if got := rec.Header().Get("Retry-After"); got != "1" {
			t.Errorf("Retry-After = %q, want 1", got)
		}
		return nil
	}); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestPasswordSetup(t *testing.T) {
	const password = "a-long-new-password"

	inTx(t, appPool(t), func(ctx context.Context, tx pgx.Tx) {
		h := httpapi.New(tx, auth.NewSessionManager(scs.New().Store, true))
		post := func(t *testing.T, path string, body map[string]string, want int) {
			t.Helper()
			if rec := doJSON(t, h, http.MethodPost, path, body, nil, nil); rec.Code != want {
				t.Fatalf("POST %s = %d, want %d (body=%s)", path, rec.Code, want, rec.Body.String())
			}
		}
		setup := func(t *testing.T, email, token, password string, want int) {
			t.Helper()
			post(t, "/auth/password-setup", map[string]string{"email": email, "token": token, "password": password}, want)
		}
		login := func(t *testing.T, email, password string, want int) {
			t.Helper()
			post(t, "/auth/login", map[string]string{"email": email, "password": password}, want)
		}

		t.Run("owner sets a password once and enters", func(t *testing.T) {
			email, business := newOwner(ctx, t, tx)
			token := business.Setup.Token

			login(t, email, token, http.StatusUnauthorized)
			setup(t, email, token, "too-short", http.StatusUnprocessableEntity)
			setup(t, email, "wrong", password, http.StatusForbidden)
			// Rejected attempts do not spend the access.
			setup(t, strings.ToUpper(email), token, password, http.StatusNoContent)
			login(t, email, password, http.StatusOK)

			setup(t, email, token, "another-long-password", http.StatusForbidden)
			login(t, email, password, http.StatusOK)

			if _, err := auth.RenewPasswordSetup(ctx, tx, email); !errors.Is(err, auth.ErrNoPendingPasswordSetup) {
				t.Errorf("renewing after setting the password: error = %v, want ErrNoPendingPasswordSetup", err)
			}
		})

		t.Run("access of another user", func(t *testing.T) {
			_, business := newOwner(ctx, t, tx)
			other, _ := newOwner(ctx, t, tx)
			setup(t, other, business.Setup.Token, password, http.StatusForbidden)
			setup(t, "nobody-"+uuid.NewString()+"@example.com", business.Setup.Token, password, http.StatusForbidden)
		})

		t.Run("expired access is renewed", func(t *testing.T) {
			email, business := newOwner(ctx, t, tx)
			execAs(ctx, t, tx, business.TenantID,
				"UPDATE users SET password_setup_expires_at = $1 WHERE tenant_id = $2", time.Now().Add(-time.Minute), business.TenantID)
			setup(t, email, business.Setup.Token, password, http.StatusForbidden)

			renewed, err := auth.RenewPasswordSetup(ctx, tx, email)
			if err != nil {
				t.Fatalf("RenewPasswordSetup() error = %v", err)
			}
			setup(t, email, business.Setup.Token, password, http.StatusForbidden)
			setup(t, email, renewed.Token, password, http.StatusNoContent)
			login(t, email, password, http.StatusOK)
		})

		t.Run("inactive user", func(t *testing.T) {
			email, business := newOwner(ctx, t, tx)
			execAs(ctx, t, tx, business.TenantID,
				"UPDATE users SET is_active = false WHERE tenant_id = $1", business.TenantID)
			setup(t, email, business.Setup.Token, password, http.StatusForbidden)
			if _, err := auth.RenewPasswordSetup(ctx, tx, email); !errors.Is(err, auth.ErrNoPendingPasswordSetup) {
				t.Errorf("RenewPasswordSetup() error = %v, want ErrNoPendingPasswordSetup", err)
			}
		})
	})
}
