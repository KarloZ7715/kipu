package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func TestSaleExplainsExpiredStock(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	// 5 expired units and 30 sellable ones.
	s := env.seedLots(t, owner)
	var presentation struct {
		ID uuid.UUID `json:"id"`
	}
	env.cash(t, http.MethodPost, "/products/"+s.product.String()+"/presentations", map[string]any{
		"name": "Unidad", "conversion_factor": "1", "sale_price_cents": 100_000,
		"price_includes_tax": true, "tax_type": "excluido", "tax_rate": "0.00",
	}, owner, http.StatusCreated, &presentation)
	_, register := env.openRegister(t, "CAJA-1", owner)

	sell := func(quantity string, cents int64, want int, picks ...map[string]any) (message string, value map[string]string) {
		t.Helper()
		item := map[string]any{"presentation_id": presentation.ID, "quantity": quantity}
		if len(picks) > 0 {
			item["picks"] = picks
		}
		raw := env.cash(t, http.MethodPost, "/sales", map[string]any{
			"client_sale_id": uuid.New(), "session_id": register.OpenSession.ID,
			"items":    []any{item},
			"payments": []any{map[string]any{"method": "nequi", "amount_cents": cents}},
		}, owner, want, nil)
		var problem struct {
			Detail string `json:"detail"`
			Errors []struct {
				Message string            `json:"message"`
				Value   map[string]string `json:"value"`
			} `json:"errors"`
		}
		if err := json.Unmarshal([]byte(raw), &problem); err != nil {
			t.Fatal(err)
		}
		if len(problem.Errors) == 0 {
			return problem.Detail, nil
		}
		return problem.Errors[0].Message, problem.Errors[0].Value
	}
	const (
		generic = "insufficient stock for product"
		expired = "insufficient unexpired stock for product; expired lots cannot be sold"
	)
	check := func(quantity string, cents int64, message, available, expiredQuantity string) {
		t.Helper()
		gotMessage, value := sell(quantity, cents, http.StatusConflict)
		gotExpired, present := value["expired_quantity"]
		if gotMessage != message || value["available"] != available || value["requested"] == "" ||
			gotExpired != expiredQuantity || present != (expiredQuantity != "") {
			t.Errorf("sell %s = %q %v, want %q, available %s, expired %q",
				quantity, gotMessage, value, message, available, expiredQuantity)
		}
	}

	check("31", 3_100_000, expired, "30.000", "5.000")
	check("36", 3_600_000, generic, "30.000", "5.000")
	if message, _ := sell("1", 100_000, http.StatusConflict, map[string]any{"batch_id": s.expired, "quantity": "1"}); message != "lot is expired" {
		t.Errorf("sell an expired pick = %q, want lot is expired", message)
	}

	sell("30", 3_000_000, http.StatusCreated)
	check("1", 100_000, expired, "0.000", "5.000")

	env.setSupervisorPIN(t, owner)
	env.cash(t, http.MethodPost, "/inventory/batch-disposals", map[string]any{
		"id": uuid.New(), "location_id": s.location, "batch_id": s.expired,
		"kind": "writeoff", "quantity": "5", "reason": "expired",
		"approval": map[string]any{"user_id": env.me(t, owner).UserID, "pin": supervisorPIN},
	}, owner, http.StatusCreated, nil)
	check("1", 100_000, generic, "0.000", "")
}
