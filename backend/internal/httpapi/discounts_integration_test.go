package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func TestDiscountPolicy(t *testing.T) {
	env, cookies, cookieB := setupCatalogTest(t)
	const path = "/discount-policy"
	limit := func(percent string) map[string]any { return map[string]any{"cashier_limit_percent": percent} }

	for _, tt := range []struct {
		name, method string
		body         any
		cookie       *http.Cookie
		want         int
	}{
		{"anonymous get", http.MethodGet, nil, nil, http.StatusUnauthorized},
		{"anonymous set", http.MethodPut, limit("5"), nil, http.StatusUnauthorized},
		{"warehouse get", http.MethodGet, nil, cookies[auth.RoleWarehouse], http.StatusForbidden},
		{"cashier set", http.MethodPut, limit("100"), cookies[auth.RoleCashier], http.StatusForbidden},
		{"not a number", http.MethodPut, limit("abc"), cookies[auth.RoleOwner], http.StatusUnprocessableEntity},
		{"over 100", http.MethodPut, limit("100.5"), cookies[auth.RoleOwner], http.StatusUnprocessableEntity},
		{"admin set", http.MethodPut, limit("7.5"), cookies[auth.RoleAdmin], http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) { env.cash(t, tt.method, path, tt.body, tt.cookie, tt.want, nil) })
	}
	if body := env.cash(t, http.MethodGet, path, nil, cookies[auth.RoleCashier], http.StatusOK, nil); !strings.Contains(body, `"7.50"`) {
		t.Errorf("policy = %s, want 7.50", body)
	}
	if body := env.cash(t, http.MethodGet, path, nil, cookieB, http.StatusOK, nil); !strings.Contains(body, `"0.00"`) {
		t.Errorf("policy of another tenant = %s, want 0.00", body)
	}
}

func TestDiscountErrors(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner, cashier := cookies[auth.RoleOwner], cookies[auth.RoleCashier]
	session := env.openSession(t, owner)
	var product ProductDetailBody
	env.cash(t, http.MethodPost, "/products", map[string]any{
		"name": "Rice", "base_unit": "unit", "min_stock": "0", "presentations": []map[string]any{{
			"name": "Bag", "conversion_factor": "1", "sale_price_cents": 100_000, "price_includes_tax": false, "tax_type": "excluido", "tax_rate": "0",
		}},
	}, owner, http.StatusCreated, &product)

	sale := func(fields map[string]any) map[string]any {
		body := map[string]any{
			"client_sale_id": uuid.New(), "session_id": session,
			"items":    []map[string]any{{"presentation_id": product.Presentations[0].ID, "quantity": "1"}},
			"payments": []map[string]any{{"method": "nequi", "amount_cents": 90_000}},
		}
		for k, v := range fields {
			body[k] = v
		}
		return body
	}
	discounted := map[string]any{"discount_percent": "10"}

	if body := env.cash(t, http.MethodPost, "/sales", sale(discounted), cashier, http.StatusForbidden, nil); !strings.Contains(body, "supervisor approval required") {
		t.Errorf("body = %s, want it to ask for a supervisor", body)
	}
	discounted["approval"] = map[string]any{"user_id": env.setSupervisorPIN(t, owner), "pin": supervisorPIN}
	var saved SaleDetailBody
	env.cash(t, http.MethodPost, "/sales", sale(discounted), cashier, http.StatusCreated, &saved)
	if saved.DiscountCents != 10_000 || saved.TotalCents != 90_000 || saved.AuthorizedBy == nil {
		t.Errorf("sale = %+v, want 10,000 off, approved", saved)
	}

	wrongTotal := map[string]any{"discount_percent": "10", "total_cents": 89_999}
	body := env.cash(t, http.MethodPost, "/sales", sale(wrongTotal), owner, http.StatusConflict, nil)
	if !strings.Contains(body, "body.total_cents") || !strings.Contains(body, `"total_cents":90000`) {
		t.Errorf("body = %s, want the right total at body.total_cents", body)
	}
	both := map[string]any{"discount_percent": "10", "discount_cents": 10_000}
	if body := env.cash(t, http.MethodPost, "/sales", sale(both), owner, http.StatusUnprocessableEntity, nil); !strings.Contains(body, "body.discount_percent") {
		t.Errorf("body = %s, want an error at body.discount_percent", body)
	}
}
