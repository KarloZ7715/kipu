package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// cash sends a request, checks its status, and decodes a successful body into
// out when out is not nil.
func (e *catalogTestEnv) cash(t *testing.T, method, path string, payload any, cookie *http.Cookie, want int, out any) string {
	t.Helper()
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, jsonRequest(t, method, path, payload, cookie))
	if rec.Code != want {
		t.Fatalf("%s %s = %d, want %d; body=%s", method, path, rec.Code, want, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return rec.Body.String()
}

func (e *catalogTestEnv) addLocation(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		l, err := store.New(tx).CreateLocation(e.ctx, store.CreateLocationParams{TenantID: e.tenantA, Name: name})
		id = l.ID
		return err
	}); err != nil {
		t.Fatalf("create location: %v", err)
	}
	return id
}

func registerBody(code string) map[string]any {
	return map[string]any{"code": code, "name": "Mostrador"}
}

func TestCashRegisterRoles(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	env.addLocation(t, "Main cash")
	var reg CashRegisterBody
	env.cash(t, http.MethodPost, "/cash-registers", registerBody("caja-1"), cookies[auth.RoleAdmin], http.StatusCreated, &reg)
	path := "/cash-registers/" + reg.ID.String()
	update := map[string]any{"code": "CAJA-1", "name": "X", "is_active": true}
	opening := map[string]any{"opening_cash_cents": 1}

	for _, tt := range []struct {
		name, method, path string
		body               any
		cookie             *http.Cookie
		want               int
	}{
		{"anonymous list", http.MethodGet, "/cash-registers", nil, nil, http.StatusUnauthorized},
		{"anonymous create", http.MethodPost, "/cash-registers", registerBody("X"), nil, http.StatusUnauthorized},
		{"anonymous update", http.MethodPut, path, update, nil, http.StatusUnauthorized},
		{"anonymous open", http.MethodPost, path + "/sessions", opening, nil, http.StatusUnauthorized},
		{"warehouse list", http.MethodGet, "/cash-registers", nil, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"warehouse open", http.MethodPost, path + "/sessions", opening, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"cashier create", http.MethodPost, "/cash-registers", registerBody("X"), cookies[auth.RoleCashier], http.StatusForbidden},
		{"cashier update", http.MethodPut, path, update, cookies[auth.RoleCashier], http.StatusForbidden},
		{"cashier list", http.MethodGet, "/cash-registers", nil, cookies[auth.RoleCashier], http.StatusOK},
		{"other tenant update", http.MethodPut, path, update, cookieB, http.StatusNotFound},
		{"other tenant open", http.MethodPost, path + "/sessions", opening, cookieB, http.StatusNotFound},
		{"cashier open", http.MethodPost, path + "/sessions", opening, cookies[auth.RoleCashier], http.StatusCreated},
	} {
		t.Run(tt.name, func(t *testing.T) { env.cash(t, tt.method, tt.path, tt.body, tt.cookie, tt.want, nil) })
	}

	var other struct{ Items []CashRegisterBody }
	env.cash(t, http.MethodGet, "/cash-registers", nil, cookieB, http.StatusOK, &other)
	if len(other.Items) != 0 {
		t.Errorf("tenant B registers = %+v, want none", other.Items)
	}
}

func TestCashRegisterLifecycle(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	env.addLocation(t, "Main cash")

	var reg CashRegisterBody
	env.cash(t, http.MethodPost, "/cash-registers", registerBody("caja-2"), owner, http.StatusCreated, &reg)
	if reg.Code != "CAJA-2" || !reg.IsActive || reg.OpenSession != nil || reg.LocationName != "Main cash" {
		t.Fatalf("created register = %+v, want an active, closed CAJA-2", reg)
	}
	path := "/cash-registers/" + reg.ID.String()

	// Codes are unique whatever their case, when creating and when renaming.
	body := env.cash(t, http.MethodPost, "/cash-registers", registerBody("CAJA-2"), owner, http.StatusConflict, nil)
	if !strings.Contains(body, "body.code") {
		t.Errorf("duplicate code body = %s, want an error at body.code", body)
	}
	env.cash(t, http.MethodPost, "/cash-registers", registerBody("CAJA-1"), owner, http.StatusCreated, nil)
	env.cash(t, http.MethodPut, path, map[string]any{"code": "caja-1", "name": "X", "is_active": true}, owner, http.StatusConflict, nil)

	// An inactive register cannot open a session until it is reactivated.
	off := map[string]any{"code": "CAJA-2", "name": "Fondo", "is_active": false}
	on := map[string]any{"code": "CAJA-2", "name": "Fondo", "is_active": true}
	opening := map[string]any{"opening_cash_cents": 5_000_000}
	env.cash(t, http.MethodPut, path, off, owner, http.StatusOK, &reg)
	if reg.IsActive || reg.Name != "Fondo" {
		t.Fatalf("deactivated register = %+v", reg)
	}
	env.cash(t, http.MethodPost, path+"/sessions", opening, owner, http.StatusConflict, nil)
	env.cash(t, http.MethodPut, path, on, owner, http.StatusOK, nil)

	body = env.cash(t, http.MethodPost, path+"/sessions", opening, cookies[auth.RoleCashier], http.StatusCreated, &reg)
	if reg.OpenSession == nil || reg.OpenSession.OpenedByName != "Tenant A SAS cashier" || reg.OpenSession.OpenedAt.IsZero() {
		t.Fatalf("register after opening = %+v, want a session opened by the cashier", reg)
	}
	if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(tx pgx.Tx) error {
		s, err := store.New(tx).GetOpenCashSession(env.ctx, store.GetOpenCashSessionParams{TenantID: env.tenantA, RegisterID: reg.ID})
		if err == nil && (s.ID != reg.OpenSession.ID || s.OpeningCashCents != 5_000_000) {
			t.Errorf("stored session = %+v, want %s with 5000000 cents", s, reg.OpenSession.ID)
		}
		return err
	}); err != nil {
		t.Fatalf("GetOpenCashSession() error = %v", err)
	}
	env.cash(t, http.MethodPost, path+"/sessions", opening, owner, http.StatusConflict, nil)
	env.cash(t, http.MethodPut, path, off, owner, http.StatusConflict, nil)
	env.cash(t, http.MethodPut, path, on, owner, http.StatusOK, nil) // Renaming an open register is fine.

	var list struct{ Items []CashRegisterBody }
	body += env.cash(t, http.MethodGet, "/cash-registers", nil, cookies[auth.RoleCashier], http.StatusOK, &list)
	if len(list.Items) != 2 || list.Items[0].Code != "CAJA-1" || list.Items[0].OpenSession != nil ||
		list.Items[1].OpenSession == nil || list.Items[1].OpenSession.ID != reg.OpenSession.ID {
		t.Fatalf("registers = %+v, want CAJA-1 closed and CAJA-2 open", list.Items)
	}
	// Two registers can be open at once.
	env.cash(t, http.MethodPost, "/cash-registers/"+list.Items[0].ID.String()+"/sessions", opening, owner, http.StatusCreated, nil)
	env.cash(t, http.MethodGet, "/cash-registers", nil, owner, http.StatusOK, &list)
	if list.Items[0].OpenSession == nil || list.Items[1].OpenSession == nil {
		t.Fatalf("registers = %+v, want both open", list.Items)
	}
	if strings.Contains(body, "expected") {
		t.Errorf("a cashier's responses mention the expected cash: %s", body)
	}

	env.cash(t, http.MethodPost, "/cash-registers/"+uuid.NewString()+"/sessions", opening, owner, http.StatusNotFound, nil)
	for _, amount := range []any{-1, 100_000_000_001, 1.5} {
		env.cash(t, http.MethodPost, path+"/sessions", map[string]any{"opening_cash_cents": amount}, owner, http.StatusUnprocessableEntity, nil)
	}
}

func TestCashRegisterLocation(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	withLocation := func(code string, id uuid.UUID) map[string]any {
		b := registerBody(code)
		b["location_id"] = id
		return b
	}

	env.cash(t, http.MethodPost, "/cash-registers", registerBody("A"), owner, http.StatusUnprocessableEntity, nil)
	env.addLocation(t, "Cash one")
	second := env.addLocation(t, "Cash two")
	env.cash(t, http.MethodPost, "/cash-registers", registerBody("A"), owner, http.StatusUnprocessableEntity, nil)
	env.cash(t, http.MethodPost, "/cash-registers", withLocation("A", uuid.New()), owner, http.StatusUnprocessableEntity, nil)

	var reg CashRegisterBody
	env.cash(t, http.MethodPost, "/cash-registers", withLocation("A", second), owner, http.StatusCreated, &reg)
	if reg.LocationID != second || reg.LocationName != "Cash two" {
		t.Errorf("register = %+v, want it at the second location", reg)
	}
}

func TestCashRegisterAfterClosing(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	env.addLocation(t, "Main cash")

	var reg CashRegisterBody
	env.cash(t, http.MethodPost, "/cash-registers", registerBody("CAJA-1"), owner, http.StatusCreated, &reg)
	sessions := "/cash-registers/" + reg.ID.String() + "/sessions"
	opening := map[string]any{"opening_cash_cents": 0}
	env.cash(t, http.MethodPost, sessions, opening, owner, http.StatusCreated, &reg)
	closed := reg.OpenSession.ID
	if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(env.ctx, `UPDATE cash_register_sessions SET expected_cash_cents = 0, counted_cash_cents = 0,
			discrepancy_cents = 0, closed_by = opened_by, closed_at = now() WHERE tenant_id = $1 AND id = $2`, env.tenantA, closed)
		return err
	}); err != nil {
		t.Fatalf("close session: %v", err)
	}

	list := func() []CashRegisterBody {
		var l struct{ Items []CashRegisterBody }
		env.cash(t, http.MethodGet, "/cash-registers", nil, owner, http.StatusOK, &l)
		return l.Items
	}
	if got := list(); len(got) != 1 || got[0].OpenSession != nil {
		t.Fatalf("registers after closing = %+v, want one without an open session", got)
	}
	env.cash(t, http.MethodPost, sessions, opening, owner, http.StatusCreated, nil)
	if got := list(); len(got) != 1 || got[0].OpenSession == nil || got[0].OpenSession.ID == closed {
		t.Fatalf("registers after reopening = %+v, want one with a new session", got)
	}
}
