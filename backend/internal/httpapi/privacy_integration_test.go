package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
)

const policyDetail = "Privacy policy acceptance required."

func TestPrivacyPolicyHoldsUsersBackUntilTheyAccept(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		h := newDeviceAPI(tx, httpapi.WithPrivacyPolicyRequired(true))
		s := seedShop(ctx, t, tx)

		policy := decodeInto[struct {
			Version  string   `json:"version"`
			Summary  []string `json:"summary_points"`
			Required bool     `json:"required"`
		}](t, doJSON(t, h, http.MethodGet, "/privacy-policy", nil, nil, nil))
		if policy.Version != auth.CurrentUserPolicyVersion || !policy.Required || len(policy.Summary) == 0 {
			t.Fatalf("policy = %+v", policy)
		}

		requireHeld := func(session *http.Cookie, held bool) {
			t.Helper()
			if got := me(t, h, session).PolicyAcceptanceRequired; got != held {
				t.Errorf("policy_acceptance_required = %t, want %t", got, held)
			}
			rec := doJSON(t, h, http.MethodGet, "/sales", nil, []*http.Cookie{session}, nil)
			want := http.StatusOK
			if held {
				want = http.StatusForbidden
			}
			if rec.Code != want || held && !strings.Contains(rec.Body.String(), policyDetail) {
				t.Errorf("GET /sales = %d %s, want %d", rec.Code, rec.Body.String(), want)
			}
		}
		accept := func(session *http.Cookie, version string, want int) {
			t.Helper()
			rec := doJSON(t, h, http.MethodPost, "/auth/me/policy-acceptance",
				map[string]any{"version": version}, []*http.Cookie{session}, nil)
			wantCode(t, rec, want)
			if want == http.StatusOK && decodePrincipal(t, rec).PolicyAcceptanceRequired {
				t.Error("acceptance answers that it is still required")
			}
		}

		cashier := login(t, h, s.cashier.email, cashierPassword)
		requireHeld(cashier, true)
		request(t, h, cashier, http.MethodGet, "/auth/pin-users", nil, http.StatusOK)
		accept(cashier, "2000-01-v1", http.StatusConflict)
		requireHeld(cashier, true)
		accept(cashier, auth.CurrentUserPolicyVersion, http.StatusOK)
		requireHeld(cashier, false)
		accept(cashier, auth.CurrentUserPolicyVersion, http.StatusOK)
		requireHeld(login(t, h, s.cashier.email, cashierPassword), false)

		// Switching cashiers answers for whoever takes over.
		rec := pinSwitch(t, h, cashier, s.second.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		second := findCookie(t, rec, auth.SessionCookieName)
		requireHeld(second, true)
		rec = pinSwitch(t, h, second, s.cashier.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		requireHeld(findCookie(t, rec, auth.SessionCookieName), false)

		_, device := insertDevice(ctx, t, tx, s, "Counter", time.Hour)
		rec = devicePINLogin(t, h, device, s.second.userID, devicePIN)
		wantCode(t, rec, http.StatusOK)
		second = findCookie(t, rec, auth.SessionCookieName)
		requireHeld(second, true)
		request(t, h, second, http.MethodPost, "/auth/logout", nil, http.StatusNoContent)

		owner := login(t, h, s.email, s.password)
		accept(owner, auth.CurrentUserPolicyVersion, http.StatusOK)
		users := decodeInto[struct {
			Items []httpapi.UserBody `json:"items"`
		}](t, doJSON(t, h, http.MethodGet, "/users", nil, []*http.Cookie{owner}, nil))
		accepted := map[string]bool{}
		for _, u := range users.Items {
			accepted[u.FullName] = u.PolicyAccepted
		}
		if !accepted[s.fullName] || !accepted[s.cashier.fullName] || accepted[s.second.fullName] {
			t.Errorf("policy_accepted = %v, want the owner and the first cashier", accepted)
		}
	})
}

// The policy is published but not enforced until the server says so.
func TestPrivacyPolicyIsNotRequiredByDefault(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		h := newDeviceAPI(tx)
		s := seedShop(ctx, t, tx)
		cashier := login(t, h, s.cashier.email, cashierPassword)

		if me(t, h, cashier).PolicyAcceptanceRequired {
			t.Error("policy_acceptance_required = true, want false")
		}
		request(t, h, cashier, http.MethodGet, "/sales", nil, http.StatusOK)
		policy := decodeInto[struct {
			Required bool `json:"required"`
		}](t, doJSON(t, h, http.MethodGet, "/privacy-policy", nil, nil, nil))
		if policy.Required {
			t.Error("required = true, want false")
		}
	})
}
