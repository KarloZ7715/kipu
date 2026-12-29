package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

func jsonRequest(t *testing.T, method, path string, payload any, cookie *http.Cookie) *http.Request {
	t.Helper()
	var body *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(raw)
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return req
}

func TestPurchasingRoleMatrixAndSupplierCRUD(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)

	// Unauthenticated is rejected with 401.
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, "/suppliers", nil, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /suppliers = %d, want 401", rec.Code)
	}

	// Owner creates a supplier with dotted NIT; NIT is normalized.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/suppliers", map[string]any{
		"name": "Distribuidora Andina",
		"nit":  "900.555.111-1",
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusCreated {
		t.Fatalf("owner POST /suppliers = %d, body=%s", rec.Code, rec.Body.String())
	}
	var sup SupplierBody
	if err := json.Unmarshal(rec.Body.Bytes(), &sup); err != nil {
		t.Fatalf("decode supplier: %v", err)
	}
	if sup.NIT == nil || *sup.NIT != "900555111-1" || !sup.IsActive {
		t.Fatalf("unexpected supplier: %+v", sup)
	}

	// Duplicate NIT (without dots) returns 409.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/suppliers", map[string]any{
		"name": "Otro Nombre",
		"nit":  "900555111-1",
	}, cookiesA[auth.RoleAdmin]))
	if rec.Code != http.StatusConflict {
		t.Fatalf("dup NIT POST /suppliers = %d, want 409", rec.Code)
	}

	// Warehouse can read suppliers, but cannot create or update them.
	for _, tc := range []struct {
		method string
		path   string
		body   any
		want   int
	}{
		{http.MethodGet, "/suppliers", nil, http.StatusOK},
		{http.MethodGet, "/suppliers/" + sup.ID.String(), nil, http.StatusOK},
		{http.MethodPost, "/suppliers", map[string]any{"name": "Warehouse Blocked"}, http.StatusForbidden},
		{http.MethodPut, "/suppliers/" + sup.ID.String(), map[string]any{"name": "X", "is_active": true}, http.StatusForbidden},
	} {
		rec = httptest.NewRecorder()
		env.handler.ServeHTTP(rec, jsonRequest(t, tc.method, tc.path, tc.body, cookiesA[auth.RoleWarehouse]))
		if rec.Code != tc.want {
			t.Fatalf("warehouse %s %s = %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}

	// Cashier is forbidden on all purchasing routes (reads and writes expose costs).
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/suppliers", nil},
		{http.MethodGet, "/suppliers/" + sup.ID.String(), nil},
		{http.MethodPost, "/suppliers", map[string]any{"name": "Cashier Blocked"}},
		{http.MethodPut, "/suppliers/" + sup.ID.String(), map[string]any{"name": "Cashier Blocked", "is_active": true}},
		{http.MethodGet, "/purchases", nil},
		{http.MethodGet, "/purchases/" + uuid.NewString(), nil},
		{http.MethodPost, "/purchases", map[string]any{"supplier_id": sup.ID, "purchased_on": "2026-12-20", "items": []map[string]any{}}},
	} {
		rec = httptest.NewRecorder()
		env.handler.ServeHTTP(rec, jsonRequest(t, tc.method, tc.path, tc.body, cookiesA[auth.RoleCashier]))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("cashier %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}

	// Searching by dotted NIT finds the stored normalized NIT.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, "/suppliers?q=900.555.111-1", nil, cookiesA[auth.RoleWarehouse]))
	if rec.Code != http.StatusOK {
		t.Fatalf("dotted NIT search = %d, body=%s", rec.Code, rec.Body.String())
	}
	var supList struct {
		Items []SupplierBody `json:"items"`
		Total int64          `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &supList); err != nil || supList.Total != 1 || supList.Items[0].ID != sup.ID {
		t.Fatalf("dotted NIT search result = (%+v, %v), want 1 match", supList, err)
	}

	// Tenant B cannot see or update Tenant A's supplier.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, "/suppliers/"+sup.ID.String(), nil, cookieB))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET /suppliers = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPut, "/suppliers/"+sup.ID.String(), map[string]any{
		"name":      "Hijacked",
		"is_active": true,
	}, cookieB))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant PUT /suppliers = %d, want 404", rec.Code)
	}

	// Admin updates & deactivates supplier.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPut, "/suppliers/"+sup.ID.String(), map[string]any{
		"name":      "Distribuidora Andina SAS",
		"nit":       "900555111-1",
		"is_active": false,
	}, cookiesA[auth.RoleAdmin]))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin PUT /suppliers = %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestPurchaseReceptionAvgCostIdempotencyAndRollback(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)
	seedDefaultLocation(t, env.tx, env.tenantA)

	// Create supplier and a product with 2 presentations (Box x12 and Unit x1).
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/suppliers", map[string]any{
		"name": "Proveedor Central",
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create supplier = %d", rec.Code)
	}
	var sup SupplierBody
	_ = json.Unmarshal(rec.Body.Bytes(), &sup)

	prod, err := catalog.CreateProduct(env.ctx, env.tx, env.tenantA, catalog.ProductInput{
		Name: "Agua 600 ml", BaseUnit: "unit", IsActive: true,
	}, []catalog.PresentationInput{
		{Name: "Caja x12", ConversionFactor: "12", SalePriceCents: 2_800_000, PriceIncludesTax: true, TaxType: "excluido", TaxRate: "0", IsActive: true},
		{Name: "Unidad", ConversionFactor: "1", SalePriceCents: 250_000, PriceIncludesTax: true, TaxType: "excluido", TaxRate: "0", IsActive: true},
	})
	if err != nil {
		t.Fatalf("seed product: %v", err)
	}
	var boxID, unitID uuid.UUID
	for _, pr := range prod.Presentations {
		if pr.Name == "Caja x12" {
			boxID = pr.ID
		} else {
			unitID = pr.ID
		}
	}

	// 1. Warehouse receives 2 boxes @ $24,000 ($2,000/unit) + 6 units @ $2,500 ($2,500/unit).
	//    Base qty = 24 + 6 = 30 units.
	//    Weighted avg_cost = (24*2000 + 6*2500) / 30 = 63000 / 30 = $2,100/unit = 2_100_000_000 micros.
	clientID := uuid.New()
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"id":                      clientID,
		"supplier_id":             sup.ID,
		"supplier_invoice_number": "FV-2001",
		"purchased_on":            "2026-12-20",
		"items": []map[string]any{
			{"presentation_id": boxID, "quantity": "2", "unit_cost_cents": 2_400_000},
			{"presentation_id": unitID, "quantity": "6", "unit_cost_cents": 250_000},
		},
	}, cookiesA[auth.RoleWarehouse]))
	if rec.Code != http.StatusCreated {
		t.Fatalf("warehouse POST /purchases = %d, body=%s", rec.Code, rec.Body.String())
	}
	var detail PurchaseDetailBody
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode purchase: %v", err)
	}
	if detail.ID != clientID || detail.TotalCents != 6_300_000 || len(detail.Items) != 2 {
		t.Fatalf("unexpected purchase detail: %+v", detail)
	}
	if detail.Items[0].BaseQuantity != "24.000" || detail.Items[0].BaseUnitCost != "2000.000000" {
		t.Fatalf("unexpected line 1 conversions: %+v", detail.Items[0])
	}

	// Verify stock_balances quantity (30.000), avg_cost (2100.000000), and movement origin in Postgres.
	var qtyMilli, avgMicros int64
	var purchaseMovCount int
	err = database.WithTenant(env.ctx, env.tx, env.tenantA, func(inner pgx.Tx) error {
		if err := inner.QueryRow(env.ctx, `
SELECT (quantity * 1000)::bigint, (avg_cost * 1000000)::bigint
FROM stock_balances WHERE tenant_id = $1 AND product_id = $2`,
			env.tenantA, prod.ID).Scan(&qtyMilli, &avgMicros); err != nil {
			return err
		}
		return inner.QueryRow(env.ctx, `
SELECT count(*)
FROM inventory_movements
WHERE tenant_id = $1 AND product_id = $2
  AND movement_type = 'purchase_in'
  AND source_type = 'purchase'
  AND source_id = $3`,
			env.tenantA, prod.ID, detail.ID).Scan(&purchaseMovCount)
	})
	if err != nil {
		t.Fatalf("query balance: %v", err)
	}
	if purchaseMovCount != 2 {
		t.Fatalf("purchase movements with source_id=%s: got %d, want 2", detail.ID, purchaseMovCount)
	}
	if qtyMilli != 30_000 || avgMicros != 2_100*inventory.CostScale {
		t.Fatalf("balance = (qty=%d, avg=%d), want (30000, %d)", qtyMilli, avgMicros, 2_100*inventory.CostScale)
	}

	// 2. Retry with the same client ID (even with null invoice) returns 409 without doubling stock.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"id":           clientID,
		"supplier_id":  sup.ID,
		"purchased_on": "2026-12-20",
		"items":        []map[string]any{{"presentation_id": unitID, "quantity": "1", "unit_cost_cents": 100_000}},
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate client ID = %d, want 409", rec.Code)
	}

	// 3. Duplicate invoice (different case) returns 409.
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"supplier_id":             sup.ID,
		"supplier_invoice_number": "fv-2001",
		"purchased_on":            "2026-12-21",
		"items":                   []map[string]any{{"presentation_id": unitID, "quantity": "1", "unit_cost_cents": 100_000}},
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate invoice = %d, want 409", rec.Code)
	}

	// 4. Tenant B cannot read Tenant A's purchase (404) or reference Tenant A's supplier (422).
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, "/purchases/"+detail.ID.String(), nil, cookieB))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET /purchases = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"supplier_id":  sup.ID,
		"purchased_on": "2026-12-21",
		"items":        []map[string]any{{"presentation_id": unitID, "quantity": "1", "unit_cost_cents": 100_000}},
	}, cookieB))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cross-tenant POST /purchases = %d, want 422", rec.Code)
	}

	// 5. Atomic rollback: two lines of 99999999999 base units overflow balance on line 2
	//    after the purchase header and line 1 movement were written; nothing may persist.
	rollbackID := uuid.New()
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"id":           rollbackID,
		"supplier_id":  sup.ID,
		"purchased_on": "2026-12-21",
		"items": []map[string]any{
			{"presentation_id": unitID, "quantity": "99999999999", "unit_cost_cents": 0},
			{"presentation_id": unitID, "quantity": "99999999999", "unit_cost_cents": 0},
		},
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("overflow POST /purchases = %d, want 422 (body=%s)", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, "/purchases/"+rollbackID.String(), nil, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("rolled-back purchase still exists: status=%d", rec.Code)
	}

	// 6. List purchases ordering & invalid date range (422).
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodGet, "/purchases?date_from=2026-12-25&date_to=2026-12-20", nil, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("inverted date range = %d, want 422", rec.Code)
	}

	// 7. Retrying an already-posted client ID after supplier deactivation still returns 409 (not 422).
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPut, "/suppliers/"+sup.ID.String(), map[string]any{
		"name":      sup.Name,
		"is_active": false,
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusOK {
		t.Fatalf("deactivate supplier = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"id":           clientID,
		"supplier_id":  sup.ID,
		"purchased_on": "2026-12-20",
		"items":        []map[string]any{{"presentation_id": unitID, "quantity": "1", "unit_cost_cents": 100_000}},
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusConflict {
		t.Fatalf("retry after supplier deactivation = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestPurchaseOfLotTrackedProductWithoutLotIsRejected(t *testing.T) {
	env, cookiesA, _ := setupCatalogTest(t)
	seedDefaultLocation(t, env.tx, env.tenantA)

	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/suppliers", map[string]any{
		"name": "Droguería Central",
	}, cookiesA[auth.RoleOwner]))
	var sup SupplierBody
	if err := json.Unmarshal(rec.Body.Bytes(), &sup); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create supplier = %d, body=%s", rec.Code, rec.Body.String())
	}
	prod, err := catalog.CreateProduct(env.ctx, env.tx, env.tenantA, catalog.ProductInput{
		Name: "Acetaminofén 500 mg", BaseUnit: "unit", IsActive: true,
	}, []catalog.PresentationInput{
		{Name: "Tableta", ConversionFactor: "1", SalePriceCents: 50_000, PriceIncludesTax: true, TaxType: "excluido", TaxRate: "0", IsActive: true},
	})
	if err != nil {
		t.Fatalf("seed product: %v", err)
	}
	err = database.WithTenant(env.ctx, env.tx, env.tenantA, func(inner pgx.Tx) error {
		_, err := inner.Exec(env.ctx, "UPDATE products SET requires_lot = true WHERE tenant_id = $1 AND id = $2", env.tenantA, prod.ID)
		return err
	})
	if err != nil {
		t.Fatalf("track lots: %v", err)
	}

	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, jsonRequest(t, http.MethodPost, "/purchases", map[string]any{
		"supplier_id":  sup.ID,
		"purchased_on": "2026-12-20",
		"items":        []map[string]any{{"presentation_id": prod.Presentations[0].ID, "quantity": "1", "unit_cost_cents": 10_000}},
	}, cookiesA[auth.RoleOwner]))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /purchases = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

func TestListPurchasesByInvoiceNumber(t *testing.T) {
	env, cookiesA, cookieB := setupCatalogTest(t)
	seedDefaultLocation(t, env.tx, env.tenantA)
	owner := cookiesA[auth.RoleOwner]

	// Tenant B needs its own location, supplier, and product to post a purchase.
	var meB struct {
		TenantID uuid.UUID `json:"tenant_id"`
	}
	env.cash(t, http.MethodGet, "/auth/me", nil, cookieB, http.StatusOK, &meB)
	seedDefaultLocation(t, env.tx, meB.TenantID)

	seed := func(tenantID uuid.UUID, cookie *http.Cookie, supplierName string) (supplier, presentation uuid.UUID) {
		var sup SupplierBody
		env.cash(t, http.MethodPost, "/suppliers", map[string]any{"name": supplierName}, cookie, http.StatusCreated, &sup)
		prod, err := catalog.CreateProduct(env.ctx, env.tx, tenantID, catalog.ProductInput{
			Name: "Agua " + supplierName, BaseUnit: "unit", IsActive: true,
		}, []catalog.PresentationInput{
			{Name: "Unidad", ConversionFactor: "1", SalePriceCents: 100, PriceIncludesTax: true, TaxType: "excluido", TaxRate: "0", IsActive: true},
		})
		if err != nil {
			t.Fatalf("seed product: %v", err)
		}
		return sup.ID, prod.Presentations[0].ID
	}
	receive := func(cookie *http.Cookie, supplier, presentation uuid.UUID, invoice string) uuid.UUID {
		body := map[string]any{
			"supplier_id": supplier, "purchased_on": "2026-12-20",
			"items": []map[string]any{line(presentation, 100)},
		}
		if invoice != "" {
			body["supplier_invoice_number"] = invoice
		}
		var detail PurchaseDetailBody
		env.cash(t, http.MethodPost, "/purchases", body, cookie, http.StatusCreated, &detail)
		return detail.ID
	}

	north, presentation := seed(env.tenantA, owner, "Norte")
	south, _ := seed(env.tenantA, owner, "Sur")
	otherSupplier, otherPresentation := seed(meB.TenantID, cookieB, "Norte")

	plain := receive(owner, north, presentation, "FV-100")
	percent := receive(owner, north, presentation, "A%1")
	underscore := receive(owner, north, presentation, "B_1")
	backslash := receive(owner, north, presentation, `C\1`)
	lookalikes := receive(owner, north, presentation, "AX1-BX1-C1")
	southern := receive(owner, south, presentation, "fv-100-S")
	unnumbered := receive(owner, north, presentation, "")
	foreign := receive(cookieB, otherSupplier, otherPresentation, "FV-100-TENANT-B")

	all := []uuid.UUID{plain, percent, underscore, backslash, lookalikes, southern, unnumbered}
	tests := []struct {
		name   string
		query  url.Values
		cookie *http.Cookie
		want   []uuid.UUID
	}{
		{"omitted keeps unnumbered purchases", nil, owner, all},
		{"blank is ignored", url.Values{"invoice_number": {"  "}}, owner, all},
		{"substring ignoring case", url.Values{"invoice_number": {" v-10 "}}, owner, []uuid.UUID{plain, southern}},
		{"percent is literal", url.Values{"invoice_number": {"%"}}, owner, []uuid.UUID{percent}},
		{"underscore is literal", url.Values{"invoice_number": {"_"}}, owner, []uuid.UUID{underscore}},
		{"backslash is literal", url.Values{"invoice_number": {`\`}}, owner, []uuid.UUID{backslash}},
		{"with supplier", url.Values{"invoice_number": {"FV-100"}, "supplier_id": {south.String()}}, owner, []uuid.UUID{southern}},
		{"no match", url.Values{"invoice_number": {"TENANT-B"}}, owner, nil},
		{"other tenant", url.Values{"invoice_number": {"FV-100"}}, cookieB, []uuid.UUID{foreign}},
		{"longest allowed", url.Values{"invoice_number": {strings.Repeat("ñ", 64)}}, owner, nil},
	}
	sorted := func(ids []uuid.UUID) []uuid.UUID {
		return slices.SortedFunc(slices.Values(ids), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var page struct {
				Items []PurchaseBody `json:"items"`
				Total int64          `json:"total"`
			}
			env.cash(t, http.MethodGet, "/purchases?"+tt.query.Encode(), nil, tt.cookie, http.StatusOK, &page)
			got := make([]uuid.UUID, len(page.Items))
			for i, p := range page.Items {
				got[i] = p.ID
			}
			if !slices.Equal(sorted(got), sorted(tt.want)) || page.Total != int64(len(tt.want)) {
				t.Errorf("items = %v, total = %d, want %v", got, page.Total, tt.want)
			}
		})
	}

	env.cash(t, http.MethodGet, "/purchases?invoice_number="+strings.Repeat("a", 65), nil, owner, http.StatusUnprocessableEntity, nil)
}
