package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func TestProductMovementsRBACAndCostHiding(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)

	// Seed a location, product, supplier, and purchase via the API so real
	// purchase_in movements exist with origin metadata.
	var locID uuid.UUID
	if err := database.WithTenant(env.ctx, env.tx, env.tenantA, func(inner pgx.Tx) error {
		loc, err := store.New(inner).CreateLocation(env.ctx, store.CreateLocationParams{
			TenantID: env.tenantA,
			Name:     "Sede Principal",
		})
		if err != nil {
			return err
		}
		locID = loc.ID
		return nil
	}); err != nil {
		t.Fatalf("seed location: %v", err)
	}

	rec := env.do(http.MethodPost, "/suppliers", cookiesA[auth.RoleOwner], map[string]any{
		"name": "Drogueria Mayorista",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create supplier = %d, body=%s", rec.Code, rec.Body.String())
	}
	var sup SupplierBody
	if err := json.Unmarshal(rec.Body.Bytes(), &sup); err != nil {
		t.Fatalf("decode supplier: %v", err)
	}

	rec = env.do(http.MethodPost, "/products", cookiesA[auth.RoleOwner], map[string]any{
		"name":      "Acetaminofen 500mg",
		"base_unit": "unit",
		"presentations": []map[string]any{
			{"name": "Unidad", "conversion_factor": "1", "sale_price_cents": 150_000, "tax_type": "exento", "tax_rate": "0"},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create product = %d, body=%s", rec.Code, rec.Body.String())
	}
	var prod ProductDetailBody
	if err := json.Unmarshal(rec.Body.Bytes(), &prod); err != nil {
		t.Fatalf("decode product: %v", err)
	}

	rec = env.do(http.MethodPost, "/purchases", cookiesA[auth.RoleOwner], map[string]any{
		"supplier_id":             sup.ID,
		"supplier_invoice_number": "FV-4601",
		"purchased_on":            "2026-12-26",
		"items": []map[string]any{
			{"presentation_id": prod.Presentations[0].ID, "quantity": "10", "unit_cost_cents": 80_000},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create purchase = %d, body=%s", rec.Code, rec.Body.String())
	}
	var purchase PurchaseDetailBody
	if err := json.Unmarshal(rec.Body.Bytes(), &purchase); err != nil {
		t.Fatalf("decode purchase: %v", err)
	}

	// Add an adjustment_out movement with a reason in the same product.
	reason := "blister roto"
	ownerCtx := auth.WithPrincipal(env.ctx, auth.Principal{
		TenantID: env.tenantA, UserID: env.ownerAID, Role: auth.RoleOwner,
	})
	if err := database.WithTenant(ownerCtx, env.tx, env.tenantA, func(inner pgx.Tx) error {
		_, err := inventory.ApplyMovements(ownerCtx, inner, inventory.Source{
			Type: inventory.SourceAdjustment,
		}, []inventory.Movement{{
			LocationID:     locID,
			ProductID:      prod.ID,
			Type:           inventory.MovementAdjustmentOut,
			QtyMilli:       -2_000,
			UnitCostMicros: 800_000_000,
			Reason:         &reason,
		}})
		return err
	}); err != nil {
		t.Fatalf("apply adjustment: %v", err)
	}

	path := "/products/" + prod.ID.String() + "/movements"

	// 1. Role matrix & cross-tenant isolation.
	for _, tt := range []struct {
		name   string
		path   string
		cookie *http.Cookie
		want   int
	}{
		{"anonymous", path, nil, http.StatusUnauthorized},
		{"cashier forbidden", path, cookiesA[auth.RoleCashier], http.StatusForbidden},
		{"other tenant 404", path, cookieB, http.StatusNotFound},
		{"unknown product 404", "/products/" + uuid.NewString() + "/movements", cookiesA[auth.RoleOwner], http.StatusNotFound},
		{"bad date range 422", path + "?date_from=2026-12-27&date_to=2026-12-26", cookiesA[auth.RoleOwner], http.StatusUnprocessableEntity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, tt.path, nil, tt.cookie))
			if rec.Code != tt.want {
				t.Fatalf("GET %s = %d, want %d; body=%s", tt.path, rec.Code, tt.want, rec.Body.String())
			}
		})
	}

	// 2. Owner sees movements newest-first, source metadata, balances, costs, and never seq.
	rec = env.do(http.MethodGet, path, cookiesA[auth.RoleOwner], nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner GET %s = %d, body=%s", path, rec.Code, rec.Body.String())
	}
	rawOwner := rec.Body.String()
	if strings.Contains(rawOwner, `"seq"`) {
		t.Fatalf("owner response leaked internal seq: %s", rawOwner)
	}
	var ownerResp struct {
		ProductID   uuid.UUID            `json:"product_id"`
		ProductName string               `json:"product_name"`
		BaseUnit    string               `json:"base_unit"`
		Items       []KardexMovementBody `json:"items"`
		Total       int64                `json:"total"`
		Balances    []KardexBalanceBody  `json:"balances"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ownerResp); err != nil {
		t.Fatalf("decode owner response: %v", err)
	}
	if ownerResp.Total != 2 || len(ownerResp.Items) != 2 || len(ownerResp.Balances) != 1 {
		t.Fatalf("unexpected counts: total=%d items=%d balances=%d", ownerResp.Total, len(ownerResp.Items), len(ownerResp.Balances))
	}
	if ownerResp.Items[0].Type != "adjustment_out" || ownerResp.Items[0].BalanceAfter != "8.000" || ownerResp.Items[0].Reason == nil || *ownerResp.Items[0].Reason != reason {
		t.Fatalf("unexpected newest movement: %+v", ownerResp.Items[0])
	}
	if ownerResp.Items[0].Cost == nil || ownerResp.Items[0].Cost.AvgCostAfter == nil || *ownerResp.Items[0].Cost.AvgCostAfter != "800.000000" {
		t.Fatalf("owner missing cost on newest movement: %+v", ownerResp.Items[0].Cost)
	}
	if ownerResp.Items[1].Source == nil || ownerResp.Items[1].Source.Type != "purchase" || ownerResp.Items[1].Source.ID == nil || *ownerResp.Items[1].Source.ID != purchase.ID {
		t.Fatalf("purchase movement source = %+v, want purchase %s", ownerResp.Items[1].Source, purchase.ID)
	}
	if ownerResp.Items[1].Source.Number == nil || *ownerResp.Items[1].Source.Number != "FV-4601" {
		t.Fatalf("purchase source number = %v, want FV-4601", ownerResp.Items[1].Source.Number)
	}
	if ownerResp.Balances[0].Quantity != "8.000" || ownerResp.Balances[0].AvgCost == nil || *ownerResp.Balances[0].AvgCost != "800.000000" {
		t.Fatalf("owner balance = %+v", ownerResp.Balances[0])
	}

	// 3. Warehouse gets 200 with full movement/balance rows and zero cost keys anywhere in raw JSON.
	rec = env.do(http.MethodGet, path, cookiesA[auth.RoleWarehouse], nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("warehouse GET %s = %d, body=%s", path, rec.Code, rec.Body.String())
	}
	rawWarehouse := rec.Body.String()
	for _, forbidden := range []string{`"cost"`, `"unit_cost"`, `"avg_cost"`, `"avg_cost_after"`, `"seq"`} {
		if strings.Contains(rawWarehouse, forbidden) {
			t.Fatalf("warehouse response leaked %s: %s", forbidden, rawWarehouse)
		}
	}
	var warehouseResp struct {
		Items    []KardexMovementBody `json:"items"`
		Total    int64                `json:"total"`
		Balances []KardexBalanceBody  `json:"balances"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &warehouseResp); err != nil {
		t.Fatalf("decode warehouse response: %v", err)
	}
	if warehouseResp.Total != 2 || len(warehouseResp.Items) != 2 || len(warehouseResp.Balances) != 1 {
		t.Fatalf("warehouse counts = (total=%d, items=%d, balances=%d), want (2, 2, 1)",
			warehouseResp.Total, len(warehouseResp.Items), len(warehouseResp.Balances))
	}

	// 4. Filter by type and pagination.
	rec = env.do(http.MethodGet, path+"?type=purchase_in&limit=1&offset=0", cookiesA[auth.RoleAdmin], nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin filtered GET = %d, body=%s", rec.Code, rec.Body.String())
	}
	var filtered struct {
		Items []KardexMovementBody `json:"items"`
		Total int64                `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].Type != "purchase_in" {
		t.Fatalf("filtered response = %+v", filtered)
	}

	// 5. Location, batch, and Bogota date filters include matching rows and exclude non-matching ones.
	cot := time.FixedZone("COT", -5*3600)
	todayCOT := time.Now().In(cot).Format(time.DateOnly)
	tomorrowCOT := time.Now().In(cot).AddDate(0, 0, 1).Format(time.DateOnly)
	for _, tt := range []struct {
		name      string
		query     string
		wantTotal int64
	}{
		{"today date range", "?date_from=" + todayCOT + "&date_to=" + todayCOT, 2},
		{"tomorrow excludes today", "?date_from=" + tomorrowCOT + "&date_to=" + tomorrowCOT, 0},
		{"matching location", "?location_id=" + locID.String(), 2},
		{"other location", "?location_id=" + uuid.NewString(), 0},
		{"non-matching batch", "?batch_id=" + uuid.NewString(), 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := env.do(http.MethodGet, path+tt.query, cookiesA[auth.RoleOwner], nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s%s = %d, body=%s", path, tt.query, rec.Code, rec.Body.String())
			}
			var resp struct {
				Total int64 `json:"total"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if resp.Total != tt.wantTotal {
				t.Fatalf("%s total = %d, want %d", tt.name, resp.Total, tt.wantTotal)
			}
		})
	}
}
