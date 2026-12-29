package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func TestReturnsHTTP(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	owner, cashier := cookies[auth.RoleOwner], cookies[auth.RoleCashier]
	session := env.openSession(t, owner)
	var product ProductDetailBody
	env.cash(t, http.MethodPost, "/products", map[string]any{
		"name": "Rice", "base_unit": "unit", "min_stock": "0", "presentations": []map[string]any{{
			"name": "Bag", "conversion_factor": "1", "sale_price_cents": 100_000, "price_includes_tax": false, "tax_type": "excluido", "tax_rate": "0",
		}},
	}, owner, http.StatusCreated, &product)
	var sale SaleDetailBody
	env.cash(t, http.MethodPost, "/sales", map[string]any{
		"client_sale_id": uuid.New(), "session_id": session,
		"items":    []map[string]any{{"presentation_id": product.Presentations[0].ID, "quantity": "2"}},
		"payments": []map[string]any{{"method": "cash", "amount_cents": 200_000, "tendered_cents": 200_000}},
	}, cashier, http.StatusCreated, &sale)

	path := "/sales/" + sale.ID.String() + "/returns"
	item := func(quantity string) []map[string]any {
		return []map[string]any{{"allocation_id": sale.Items[0].Allocations[0].ID, "quantity": quantity, "destination": "restock"}}
	}
	request := func(quantity string, cents int64) map[string]any {
		return map[string]any{
			"id": uuid.New(), "session_id": session, "kind": "return", "reason": "Damaged", "items": item(quantity),
			"refunds": []map[string]any{{"method": "cash", "amount_cents": cents}},
		}
	}

	for _, tt := range []struct {
		name, method, path string
		body               any
		cookie             *http.Cookie
		want               int
	}{
		{"anonymous list", http.MethodGet, path, nil, nil, http.StatusUnauthorized},
		{"warehouse list", http.MethodGet, path, nil, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"another tenant's list", http.MethodGet, path, nil, cookieB, http.StatusNotFound},
		{"warehouse preview", http.MethodPost, path + "/preview", map[string]any{"items": item("1")}, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"another tenant's preview", http.MethodPost, path + "/preview", map[string]any{"items": item("1")}, cookieB, http.StatusNotFound},
		{"warehouse return", http.MethodPost, path, request("1", 100_000), cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"cashier without approval", http.MethodPost, path, request("1", 100_000), cashier, http.StatusForbidden},
		{"unknown session", http.MethodPost, path, func() any { r := request("1", 100_000); r["session_id"] = uuid.New(); return r }(), owner, http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) { env.cash(t, tt.method, tt.path, tt.body, tt.cookie, tt.want, nil) })
	}

	var preview struct {
		TotalCents int64         `json:"total_cents"`
		Due        RefundDueBody `json:"due"`
	}
	env.cash(t, http.MethodPost, path+"/preview", map[string]any{"items": item("1.5")}, cashier, http.StatusOK, &preview)
	if preview.TotalCents != 150_000 || preview.Due != (RefundDueBody{MoneyCents: 150_000, CashCents: 150_000}) {
		t.Errorf("preview = %+v, want 150,000", preview)
	}
	if body := env.cash(t, http.MethodPost, path, request("1", 99_999), owner, http.StatusConflict, nil); !strings.Contains(body, "body.refunds") || !strings.Contains(body, `"money_cents":100000`) {
		t.Errorf("body = %s, want what is due at body.refunds", body)
	}
	if body := env.cash(t, http.MethodPost, path, request("3", 300_000), owner, http.StatusConflict, nil); !strings.Contains(body, `"remaining":"2.000"`) {
		t.Errorf("body = %s, want what remains", body)
	}

	approved := request("1", 100_000)
	approved["approval"] = map[string]any{"user_id": env.setSupervisorPIN(t, owner), "pin": supervisorPIN}
	var created ReturnBody
	env.cash(t, http.MethodPost, path, approved, cashier, http.StatusCreated, &created)
	if created.AuthorizedByName == nil || created.TotalCents != 100_000 || created.Sequence != 1 {
		t.Errorf("return = %+v, want 100,000 approved", created)
	}
	env.cash(t, http.MethodPost, path, approved, cashier, http.StatusOK, nil)
	approved["reason"] = "Other"
	if body := env.cash(t, http.MethodPost, path, approved, cashier, http.StatusConflict, nil); !strings.Contains(body, "body.id") {
		t.Errorf("body = %s, want an error at body.id", body)
	}
	body := env.cash(t, http.MethodGet, path, nil, cashier, http.StatusOK, nil)
	if strings.Contains(body, "cogs") || strings.Contains(body, "unit_cost") || !strings.Contains(body, `"remaining":"1.000"`) {
		t.Errorf("returns = %s, want one unit left and no costs", body)
	}
	if body := env.cash(t, http.MethodGet, "/products/"+product.ID.String()+"/movements?type=return_in", nil, owner, http.StatusOK, nil); !strings.Contains(body, `"type":"sale_return"`) {
		t.Errorf("kardex = %s, want the return", body)
	}
}
