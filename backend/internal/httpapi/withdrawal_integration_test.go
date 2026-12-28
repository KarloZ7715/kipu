package httpapi

import (
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
)

const supervisorPIN = "482159"

func (e *catalogTestEnv) openSession(t *testing.T, owner *http.Cookie) uuid.UUID {
	t.Helper()
	e.addLocation(t, "Main cash")
	var reg CashRegisterBody
	e.cash(t, http.MethodPost, "/cash-registers", registerBody("CAJA-1"), owner, http.StatusCreated, &reg)
	e.cash(t, http.MethodPost, "/cash-registers/"+reg.ID.String()+"/sessions",
		map[string]any{"opening_cash_cents": 5_000_000}, owner, http.StatusCreated, &reg)
	return reg.OpenSession.ID
}

// setSupervisorPIN sets the PIN of the user of cookie and returns their ID.
func (e *catalogTestEnv) setSupervisorPIN(t *testing.T, cookie *http.Cookie) uuid.UUID {
	t.Helper()
	e.cash(t, http.MethodPut, "/auth/me/pin",
		map[string]any{"current_password": "CatalogTestPassword123!", "pin": supervisorPIN}, cookie, http.StatusNoContent, nil)
	return e.me(t, cookie).UserID
}

func (e *catalogTestEnv) me(t *testing.T, cookie *http.Cookie) PrincipalBody {
	t.Helper()
	var me PrincipalBody
	e.cash(t, http.MethodGet, "/auth/me", nil, cookie, http.StatusOK, &me)
	return me
}

func (e *catalogTestEnv) closeSession(t *testing.T, session uuid.UUID) {
	t.Helper()
	if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(e.ctx, `UPDATE cash_register_sessions SET expected_cash_cents = 0, counted_cash_cents = 0,
			discrepancy_cents = 0, closed_by = opened_by, closed_at = now() WHERE tenant_id = $1 AND id = $2`, e.tenantA, session)
		return err
	}); err != nil {
		t.Fatalf("close session: %v", err)
	}
}

func (e *catalogTestEnv) countMovements(t *testing.T) int {
	t.Helper()
	var n int
	if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, "SELECT count(*) FROM cash_movements WHERE tenant_id = $1", e.tenantA).Scan(&n)
	}); err != nil {
		t.Fatalf("count movements: %v", err)
	}
	return n
}

// withdrawal is a valid request with a new ID, except for the given fields.
func withdrawal(fields map[string]any) map[string]any {
	body := map[string]any{"id": uuid.New(), "amount_cents": 1_000_000, "reason": " Consignación "}
	maps.Copy(body, fields)
	return body
}

func approval(supervisor uuid.UUID, pin string) map[string]any {
	return map[string]any{"approval": map[string]any{"user_id": supervisor, "pin": pin}}
}

func TestCashierWithdrawal(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cashier := cookies[auth.RoleCashier]
	path := "/cash-sessions/" + env.openSession(t, cookies[auth.RoleOwner]).String() + "/withdrawals"
	me := env.me(t, cashier)

	for _, role := range []string{auth.RoleOwner, auth.RoleAdmin} {
		supervisor := env.setSupervisorPIN(t, cookies[role])
		request := withdrawal(approval(supervisor, supervisorPIN))

		rec := env.do(http.MethodPost, path, cashier, request)
		if rec.Code != http.StatusCreated {
			t.Fatalf("withdrawal approved by %s = %d, want 201; body=%s", role, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
			t.Errorf("withdrawal approved by %s set cookies %v, want the session untouched", role, got)
		}
		if strings.Contains(rec.Body.String(), "expected") {
			t.Errorf("the response mentions the expected cash: %s", rec.Body.String())
		}
		if got := env.me(t, cashier); !reflect.DeepEqual(got, me) {
			t.Errorf("GET /auth/me after the approval = %+v, want still %+v", got, me)
		}

		var createdBy, authorizedBy uuid.UUID
		var movementType, reason string
		var amount int64
		if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(tx pgx.Tx) error {
			return tx.QueryRow(env.ctx, `SELECT created_by, authorized_by, movement_type, reason, amount_cents
				FROM cash_movements WHERE tenant_id = $1 AND id = $2`, env.tenantA, request["id"]).
				Scan(&createdBy, &authorizedBy, &movementType, &reason, &amount)
		}); err != nil {
			t.Fatalf("read movement: %v", err)
		}
		if createdBy != me.UserID || authorizedBy != supervisor {
			t.Errorf("created_by, authorized_by = %s, %s; want the cashier %s and the %s %s", createdBy, authorizedBy, me.UserID, role, supervisor)
		}
		if movementType != "cash_out" || reason != "Consignación" || amount != 1_000_000 {
			t.Errorf("movement = %s %q %d, want cash_out of 1000000 with a trimmed reason", movementType, reason, amount)
		}

		body := env.cash(t, http.MethodPost, path, request, cashier, http.StatusConflict, nil)
		if !strings.Contains(body, "body.id") {
			t.Errorf("repeated ID body = %s, want an error at body.id", body)
		}
	}
	if n := env.countMovements(t); n != 2 {
		t.Errorf("got %d movements, want 2", n)
	}
}

func TestRepeatedWithdrawalAfterClosing(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cashier := cookies[auth.RoleCashier]
	session := env.openSession(t, cookies[auth.RoleOwner])
	path := "/cash-sessions/" + session.String() + "/withdrawals"
	supervisor := env.setSupervisorPIN(t, cookies[auth.RoleOwner])
	request := withdrawal(approval(supervisor, supervisorPIN))

	env.cash(t, http.MethodPost, path, request, cashier, http.StatusCreated, nil)
	env.closeSession(t, session)

	body := env.cash(t, http.MethodPost, path, request, cashier, http.StatusConflict, nil)
	if !strings.Contains(body, "body.id") || strings.Contains(body, "closed") {
		t.Errorf("repeated withdrawal body = %s, want it reported as a duplicate", body)
	}
	body = env.cash(t, http.MethodPost, path, withdrawal(approval(supervisor, supervisorPIN)), cashier, http.StatusConflict, nil)
	if strings.Contains(body, "body.id") || !strings.Contains(body, "closed") {
		t.Errorf("new withdrawal body = %s, want the session reported as closed", body)
	}
	if n := env.countMovements(t); n != 1 {
		t.Errorf("got %d movements, want 1", n)
	}
}

func TestSupervisorWithdrawsWithoutAPIN(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	path := "/cash-sessions/" + env.openSession(t, cookies[auth.RoleOwner]).String() + "/withdrawals"

	for _, role := range []string{auth.RoleOwner, auth.RoleAdmin} {
		var movement CashMovementBody
		env.cash(t, http.MethodPost, path, withdrawal(nil), cookies[role], http.StatusCreated, &movement)
		if movement.CreatedBy != env.me(t, cookies[role]).UserID || movement.AuthorizedBy != nil {
			t.Errorf("%s movement = %+v, want it created by them without an approver", role, movement)
		}
	}
}

func TestWithdrawalRejectsIneligibleSupervisorsIdentically(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner, cashier := cookies[auth.RoleOwner], cookies[auth.RoleCashier]
	path := "/cash-sessions/" + env.openSession(t, owner).String() + "/withdrawals"

	var other savedUser
	env.cash(t, http.MethodPost, "/users", userBody(auth.RoleCashier, supervisorPIN), owner, http.StatusCreated, &other)
	inactive := env.setSupervisorPIN(t, cookies[auth.RoleAdmin])
	env.cash(t, http.MethodPatch, "/users/"+inactive.String(), map[string]any{"is_active": false}, owner, http.StatusOK, nil)

	bodies := map[string]string{}
	for name, id := range map[string]uuid.UUID{
		"owner of another tenant": env.setSupervisorPIN(t, cookieB),
		"cashier":                 other.User.ID,
		"inactive admin":          inactive,
		"owner without a PIN":     env.me(t, owner).UserID,
		"unknown user":            uuid.New(),
	} {
		body := env.cash(t, http.MethodPost, path, withdrawal(approval(id, supervisorPIN)), cashier, http.StatusForbidden, nil)
		bodies[body] = name
	}
	if len(bodies) != 1 {
		t.Errorf("the rejections differ: %v", bodies)
	}
	env.cash(t, http.MethodPost, path, withdrawal(nil), cashier, http.StatusForbidden, nil)
	if n := env.countMovements(t); n != 0 {
		t.Errorf("got %d movements, want none", n)
	}
}

func TestWithdrawalLocksTheSupervisorPIN(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cashier := cookies[auth.RoleCashier]
	path := "/cash-sessions/" + env.openSession(t, cookies[auth.RoleOwner]).String() + "/withdrawals"
	supervisor := env.setSupervisorPIN(t, cookies[auth.RoleOwner])
	wrong := approval(supervisor, "000000")

	// Invalid input is rejected before checking the PIN, so it does not count.
	for range auth.PINMaxAttempts {
		request := withdrawal(wrong)
		request["reason"] = "   "
		env.cash(t, http.MethodPost, path, request, cashier, http.StatusUnprocessableEntity, nil)
	}
	for range auth.PINMaxAttempts {
		env.cash(t, http.MethodPost, path, withdrawal(wrong), cashier, http.StatusForbidden, nil)
	}
	env.cash(t, http.MethodPost, path, withdrawal(approval(supervisor, supervisorPIN)), cashier, http.StatusTooManyRequests, nil)
	if n := env.countMovements(t); n != 0 {
		t.Errorf("got %d movements, want none", n)
	}

	// A new PIN clears the lockout.
	env.setSupervisorPIN(t, cookies[auth.RoleOwner])
	env.cash(t, http.MethodPost, path, withdrawal(approval(supervisor, supervisorPIN)), cashier, http.StatusCreated, nil)
}

func TestWithdrawalErrors(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	session := env.openSession(t, owner)
	path := "/cash-sessions/" + session.String() + "/withdrawals"
	unknown := "/cash-sessions/" + uuid.NewString() + "/withdrawals"

	for _, tt := range []struct {
		name, path string
		body       map[string]any
		cookie     *http.Cookie
		want       int
	}{
		{"anonymous", path, withdrawal(nil), nil, http.StatusUnauthorized},
		{"warehouse", path, withdrawal(nil), cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"other tenant", path, withdrawal(nil), cookieB, http.StatusNotFound},
		{"unknown session", unknown, withdrawal(nil), owner, http.StatusNotFound},
		{"zero amount", path, withdrawal(map[string]any{"amount_cents": 0}), owner, http.StatusUnprocessableEntity},
		{"huge amount", path, withdrawal(map[string]any{"amount_cents": 100_000_000_001}), owner, http.StatusUnprocessableEntity},
		{"fractional amount", path, withdrawal(map[string]any{"amount_cents": 1.5}), owner, http.StatusUnprocessableEntity},
		{"blank reason", path, withdrawal(map[string]any{"reason": "  "}), owner, http.StatusUnprocessableEntity},
		{"long reason", path, withdrawal(map[string]any{"reason": strings.Repeat("a", 201)}), owner, http.StatusUnprocessableEntity},
		{"nil ID", path, withdrawal(map[string]any{"id": uuid.Nil}), owner, http.StatusUnprocessableEntity},
		{"short PIN", path, withdrawal(approval(uuid.New(), "4821")), cookies[auth.RoleCashier], http.StatusUnprocessableEntity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env.cash(t, http.MethodPost, tt.path, tt.body, tt.cookie, tt.want, nil)
		})
	}

	env.closeSession(t, session)
	body := env.cash(t, http.MethodPost, path, withdrawal(nil), owner, http.StatusConflict, nil)
	if !strings.Contains(body, "closed") {
		t.Errorf("closed session body = %s, want it to say so", body)
	}
	if n := env.countMovements(t); n != 0 {
		t.Errorf("got %d movements, want none", n)
	}
}
