package httpapi

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

// openRegister creates a register with an open session of $1,000 COP.
func (e *catalogTestEnv) openRegister(t *testing.T, code string, cookie *http.Cookie) (sessionPath string, reg CashRegisterBody) {
	t.Helper()
	e.cash(t, http.MethodPost, "/cash-registers", registerBody(code), cookie, http.StatusCreated, &reg)
	e.cash(t, http.MethodPost, "/cash-registers/"+reg.ID.String()+"/sessions",
		map[string]any{"opening_cash_cents": 100_000}, cookie, http.StatusCreated, &reg)
	return "/cash-sessions/" + reg.OpenSession.ID.String(), reg
}

func TestCashClosingRoles(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	env.addLocation(t, "Main cash")
	path, _ := env.openRegister(t, "CAJA-1", cookies[auth.RoleOwner])
	deposit := func() map[string]any {
		return map[string]any{"id": uuid.New(), "amount_cents": 5_000, "reason": "Change"}
	}
	count, note := map[string]any{"counted_cash_cents": 0}, map[string]any{"note": "Why"}

	for _, tt := range []struct {
		name, method, path string
		body               any
		cookie             *http.Cookie
		want               int
	}{
		{"anonymous deposit", http.MethodPost, path + "/deposits", deposit(), nil, http.StatusUnauthorized},
		{"anonymous close", http.MethodPost, path + "/close", count, nil, http.StatusUnauthorized},
		{"anonymous list", http.MethodGet, "/cash-sessions", nil, nil, http.StatusUnauthorized},
		{"warehouse deposit", http.MethodPost, path + "/deposits", deposit(), cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"warehouse close", http.MethodPost, path + "/close", count, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"cashier list", http.MethodGet, "/cash-sessions", nil, cookies[auth.RoleCashier], http.StatusForbidden},
		{"cashier report", http.MethodGet, path, nil, cookies[auth.RoleCashier], http.StatusForbidden},
		{"cashier note", http.MethodPost, path + "/notes", note, cookies[auth.RoleCashier], http.StatusForbidden},
		{"other tenant deposit", http.MethodPost, path + "/deposits", deposit(), cookieB, http.StatusNotFound},
		{"other tenant close", http.MethodPost, path + "/close", count, cookieB, http.StatusNotFound},
		{"other tenant report", http.MethodGet, path, nil, cookieB, http.StatusNotFound},
		{"other tenant note", http.MethodPost, path + "/notes", note, cookieB, http.StatusNotFound},
		{"negative count", http.MethodPost, path + "/close", map[string]any{"counted_cash_cents": -1}, cookies[auth.RoleOwner], http.StatusUnprocessableEntity},
		{"missing count", http.MethodPost, path + "/close", map[string]any{}, cookies[auth.RoleOwner], http.StatusUnprocessableEntity},
		{"blank closing note", http.MethodPost, path + "/close", map[string]any{"counted_cash_cents": 0, "note": " "}, cookies[auth.RoleOwner], http.StatusUnprocessableEntity},
		{"note on an open session", http.MethodPost, path + "/notes", note, cookies[auth.RoleAdmin], http.StatusConflict},
		{"admin report of an open session", http.MethodGet, path, nil, cookies[auth.RoleAdmin], http.StatusOK},
		{"cashier deposit", http.MethodPost, path + "/deposits", deposit(), cookies[auth.RoleCashier], http.StatusCreated},
	} {
		t.Run(tt.name, func(t *testing.T) { env.cash(t, tt.method, tt.path, tt.body, tt.cookie, tt.want, nil) })
	}

	repeated := deposit()
	env.cash(t, http.MethodPost, path+"/deposits", repeated, cookies[auth.RoleCashier], http.StatusCreated, nil)
	if body := env.cash(t, http.MethodPost, path+"/deposits", repeated, cookies[auth.RoleCashier], http.StatusConflict, nil); !strings.Contains(body, "body.id") {
		t.Errorf("repeated deposit body = %s, want an error at body.id", body)
	}

	var list struct{ Total int64 }
	env.cash(t, http.MethodGet, "/cash-sessions", nil, cookieB, http.StatusOK, &list)
	if list.Total != 0 {
		t.Errorf("tenant B sees %d sessions, want none", list.Total)
	}
}

func TestBlindClosing(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	env.addLocation(t, "Main cash")
	owner, cashier := cookies[auth.RoleOwner], cookies[auth.RoleCashier]
	path, reg := env.openRegister(t, "CAJA-1", owner)
	env.openRegister(t, "CAJA-2", owner)
	env.cash(t, http.MethodPost, path+"/deposits",
		map[string]any{"id": uuid.New(), "amount_cents": 23_400, "reason": "Change"}, cashier, http.StatusCreated, nil)

	count := map[string]any{"counted_cash_cents": 111_100}
	body := env.cash(t, http.MethodPost, path+"/close", count, cashier, http.StatusOK, nil)
	body += env.cash(t, http.MethodPost, path+"/close", count, cashier, http.StatusOK, nil)
	body += env.cash(t, http.MethodPost, path+"/close", map[string]any{"counted_cash_cents": 123_400}, cashier, http.StatusConflict, nil)
	// Neither the names nor the values: 123,400 expected and 12,300 missing.
	if leak := regexp.MustCompile(`expected|discrepancy|opening_cash|123400|12300`).FindString(body); leak != "" {
		t.Errorf("a cashier's closing reveals %q: %s", leak, body)
	}
	if !strings.Contains(body, `"counted_cash_cents":111100`) || !strings.Contains(body, `"payments":[]`) {
		t.Errorf("closing = %s, want the count and no digital payments", body)
	}

	var report struct {
		Session CashSessionBody
		Cash    CashTotalsBody
		Notes   []CashSessionNoteBody
	}
	env.cash(t, http.MethodPost, path+"/notes", map[string]any{"note": "Wrong change"}, owner, http.StatusCreated, nil)
	env.cash(t, http.MethodGet, path, nil, owner, http.StatusOK, &report)
	if s := report.Session; s.ExpectedCashCents == nil || *s.ExpectedCashCents != 123_400 || *s.DiscrepancyCents != -12_300 ||
		s.OpeningCashCents != 100_000 || s.ClosedByName == nil || *s.ClosedByName != "Tenant A SAS cashier" {
		t.Errorf("report session = %+v, want 12,300 missing, closed by the cashier", s)
	}
	if report.Cash.InCents != 23_400 || len(report.Notes) != 1 || report.Notes[0].Note != "Wrong change" {
		t.Errorf("report = %+v, want the deposit and the note", report)
	}

	var list struct {
		Items []CashSessionBody
		Total int64
	}
	env.cash(t, http.MethodGet, "/cash-sessions", nil, owner, http.StatusOK, &list)
	if list.Total != 2 || len(list.Items) != 2 {
		t.Errorf("sessions = %+v, want both", list)
	}
	env.cash(t, http.MethodGet, "/cash-sessions?register_id="+reg.ID.String(), nil, owner, http.StatusOK, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].RegisterCode != "CAJA-1" || *list.Items[0].DiscrepancyCents != -12_300 {
		t.Errorf("sessions of CAJA-1 = %+v, want only the closed one", list)
	}
	env.cash(t, http.MethodGet, "/cash-sessions?register_id="+reg.ID.String()+"&limit=1&offset=1", nil, owner, http.StatusOK, &list)
	if list.Total != 1 || len(list.Items) != 0 {
		t.Errorf("second page = %+v, want it empty", list)
	}
}
