package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

const costPath = "/inventory/cost-adjustments"

type costShop struct {
	*catalogTestEnv
	cookies  map[string]*http.Cookie
	other    *http.Cookie
	owner    *http.Cookie
	location uuid.UUID
	supplier uuid.UUID
}

type costProduct struct{ id, presentation uuid.UUID }

type kardexPage struct {
	Items   []KardexMovementBody `json:"items"`
	Total   int64                `json:"total"`
	Summary KardexSummaryBody    `json:"summary"`
}

type preview struct {
	PurchaseID uuid.UUID                     `json:"purchase_id"`
	CanReverse bool                          `json:"can_reverse"`
	Balances   []PurchaseReversalBalanceBody `json:"balances"`
	Blockers   []PurchaseReversalBlockerBody `json:"blockers"`
}

func newCostShop(t *testing.T) *costShop {
	t.Helper()
	env, cookies, other := setupCatalogTest(t)
	s := &costShop{
		catalogTestEnv: env, cookies: cookies, other: other, owner: cookies[auth.RoleOwner],
		location: env.addLocation(t, "Main"),
	}
	var supplier SupplierBody
	s.cash(t, http.MethodPost, "/suppliers", map[string]any{"name": "Mayorista"}, s.owner, http.StatusCreated, &supplier)
	s.supplier = supplier.ID
	return s
}

func (s *costShop) product(t *testing.T, name string) costProduct {
	t.Helper()
	p := s.createProduct(t, s.owner, map[string]any{
		"name": name,
		"presentations": []map[string]any{
			{"name": "Unidad", "conversion_factor": "1", "sale_price_cents": 150_000, "tax_type": "exento", "tax_rate": "0"},
		},
	})
	return costProduct{id: p.ID, presentation: p.Presentations[0].ID}
}

// unitLine buys some units at a cost in pesos.
func unitLine(p costProduct, units, pesos int) map[string]any {
	return map[string]any{"presentation_id": p.presentation, "quantity": fmt.Sprint(units), "unit_cost_cents": pesos * 100}
}

func (s *costShop) buy(t *testing.T, invoice string, lines ...map[string]any) PurchaseDetailBody {
	t.Helper()
	var purchase PurchaseDetailBody
	s.cash(t, http.MethodPost, "/purchases", map[string]any{
		"supplier_id": s.supplier, "supplier_invoice_number": invoice,
		"purchased_on": s.businessDay(t, -1), "items": lines,
	}, s.owner, http.StatusCreated, &purchase)
	return purchase
}

func reversalPath(purchase uuid.UUID) string { return "/purchases/" + purchase.String() + "/reversal" }

func previewPath(purchase uuid.UUID) string { return reversalPath(purchase) + "-preview" }

func (s *costShop) reverse(t *testing.T, purchase uuid.UUID) (body PurchaseDetailBody) {
	t.Helper()
	s.cash(t, http.MethodPost, reversalPath(purchase), map[string]any{"reason": "mistyped cost"}, s.owner, http.StatusCreated, &body)
	return body
}

func (s *costShop) kardex(t *testing.T, product uuid.UUID, query string, cookie *http.Cookie) (kardexPage, string) {
	t.Helper()
	var page kardexPage
	raw := s.cash(t, http.MethodGet, "/products/"+product.String()+"/movements"+query, nil, cookie, http.StatusOK, &page)
	return page, raw
}

// problem sends a request that must fail and returns the error body.
func (s *costShop) problem(t *testing.T, method, path string, body any, cookie *http.Cookie, want int) (model huma.ErrorModel) {
	t.Helper()
	s.cash(t, method, path, body, cookie, want, &model)
	return model
}

func requireDetail(t *testing.T, model huma.ErrorModel, location string) *huma.ErrorDetail {
	t.Helper()
	if len(model.Errors) != 1 || model.Errors[0].Location != location {
		t.Fatalf("errors = %+v, want one at %s", model.Errors, location)
	}
	return model.Errors[0]
}

func (s *costShop) count(t *testing.T, table string) (n int) {
	t.Helper()
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(s.ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", s.tenantA).Scan(&n)
	}); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func (s *costShop) balances(t *testing.T) (snapshot string) {
	t.Helper()
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(s.ctx, `SELECT string_agg(concat_ws(' ', id, quantity, avg_cost), ',' ORDER BY id)
			FROM stock_balances WHERE tenant_id = $1`, s.tenantA).Scan(&snapshot)
	}); err != nil {
		t.Fatalf("read balances: %v", err)
	}
	return snapshot
}

func adjustment(product uuid.UUID, expected, next string) map[string]any {
	return map[string]any{"product_id": product, "expected_avg_cost": expected, "new_unit_cost": next, "reason": "cost was 123 pesos"}
}

func TestReversePurchaseWithMistypedCostOverHTTP(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	s.buy(t, "FV-1", unitLine(p, 10, 100))
	wrong := s.buy(t, "FV-2", unitLine(p, 10, 10_000))

	var plan preview
	s.cash(t, http.MethodGet, previewPath(wrong.ID), nil, s.owner, http.StatusOK, &plan)
	if !plan.CanReverse || plan.PurchaseID != wrong.ID || len(plan.Blockers) != 0 || len(plan.Balances) != 1 {
		t.Fatalf("preview = %+v", plan)
	}
	b := plan.Balances[0]
	if b.LocationName != "Main" || b.ProductName != "Arroz" || b.BaseUnit != "unit" || b.BatchID != nil || b.LotCode != nil ||
		b.QuantityBefore != "20.000" || b.AvgCostBefore != "5050.000000" ||
		b.QuantityAfter != "10.000" || b.AvgCostAfter == nil || *b.AvgCostAfter != "100.000000" {
		t.Fatalf("preview balance = %+v", b)
	}

	reversed := s.reverse(t, wrong.ID)
	var detail PurchaseDetailBody
	s.cash(t, http.MethodGet, "/purchases/"+wrong.ID.String(), nil, s.owner, http.StatusOK, &detail)
	var list struct {
		Items []PurchaseBody `json:"items"`
	}
	raw := s.cash(t, http.MethodGet, "/purchases", nil, s.owner, http.StatusOK, &list)
	if strings.Count(raw, `"reversal":`) != 1 {
		t.Fatalf("only the reversed purchase must have a reversal: %s", raw)
	}
	bodies := []PurchaseBody{reversed.PurchaseBody, detail.PurchaseBody}
	for _, item := range list.Items {
		if item.ID == wrong.ID {
			bodies = append(bodies, item)
		}
	}
	if len(bodies) != 3 {
		t.Fatalf("reversed purchase missing from list: %+v", list)
	}
	for _, body := range bodies {
		r := body.Reversal
		if body.Status != "reversed" || r == nil || r.Reason != "mistyped cost" || r.CreatedBy != s.ownerAID ||
			r.CreatedByName != "Tenant A SAS owner" || r.ID == uuid.Nil || r.CreatedAt.IsZero() {
			t.Fatalf("purchase = %+v, reversal = %+v", body, r)
		}
	}

	page, _ := s.kardex(t, p.id, "", s.owner)
	row := page.Items[0]
	if row.Type != "purchase_reversal" || row.Source == nil || row.Source.Type != "purchase_reversal" ||
		row.Source.PurchaseID == nil || *row.Source.PurchaseID != wrong.ID || *row.Source.ID != reversed.Reversal.ID ||
		row.Source.Number == nil || *row.Source.Number != "FV-2" || row.Cost == nil || row.Cost.UnitCost != "10000.000000" ||
		row.Cost.AvgCostBefore == nil || *row.Cost.AvgCostBefore != "5050.000000" ||
		row.Cost.AvgCostAfter == nil || *row.Cost.AvgCostAfter != "100.000000" {
		t.Fatalf("kardex reversal row = %+v, source = %+v, cost = %+v", row, row.Source, row.Cost)
	}
	if bought := page.Items[1]; bought.Source.PurchaseID == nil || *bought.Source.PurchaseID != wrong.ID {
		t.Fatalf("purchase row source = %+v", bought.Source)
	}
}

func TestReversalPreviewWritesNothing(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	purchase := s.buy(t, "FV-1", unitLine(p, 10, 100))
	movements, balances := s.count(t, "inventory_movements"), s.balances(t)

	s.cash(t, http.MethodGet, previewPath(purchase.ID), nil, s.owner, http.StatusOK, nil)

	if got := s.count(t, "inventory_movements"); got != movements {
		t.Errorf("movements = %d, want %d", got, movements)
	}
	if got := s.count(t, "purchase_reversals"); got != 0 {
		t.Errorf("reversals = %d, want 0", got)
	}
	if got := s.balances(t); got != balances {
		t.Errorf("balances = %s, want %s", got, balances)
	}
}

func TestCostCorrectionRoles(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	purchase := s.buy(t, "FV-1", unitLine(p, 10, 100))
	body := adjustment(p.id, "100", "120")
	body["location_id"] = s.location // The other tenant has no location.

	for _, tc := range []struct {
		method, path   string
		valid, invalid any
	}{
		{http.MethodPost, costPath, body, map[string]any{"new_unit_cost": -1}},
		{http.MethodGet, previewPath(purchase.ID), nil, nil},
		{http.MethodPost, reversalPath(purchase.ID), map[string]any{"reason": "x"}, map[string]any{"reason": ""}},
	} {
		s.cash(t, tc.method, tc.path, tc.valid, nil, http.StatusUnauthorized, nil)
		for _, role := range []string{auth.RoleCashier, auth.RoleWarehouse} {
			s.cash(t, tc.method, tc.path, tc.valid, s.cookies[role], http.StatusForbidden, nil)
			s.cash(t, tc.method, tc.path, tc.invalid, s.cookies[role], http.StatusForbidden, nil)
		}
		s.cash(t, tc.method, tc.path, tc.valid, s.other, http.StatusNotFound, nil)
	}

	// An admin can do all three.
	admin := s.cookies[auth.RoleAdmin]
	s.cash(t, http.MethodGet, previewPath(purchase.ID), nil, admin, http.StatusOK, nil)
	s.cash(t, http.MethodPost, reversalPath(purchase.ID), map[string]any{"reason": "x"}, admin, http.StatusCreated, nil)
	s.cash(t, http.MethodPost, costPath, adjustment(p.id, "0", "120"), admin, http.StatusCreated, nil)
}

func TestBlockedReversalListsEveryBlocker(t *testing.T) {
	s := newCostShop(t)
	a, b := s.product(t, "Arroz"), s.product(t, "Frijol")
	purchase := s.buy(t, "FV-1", unitLine(a, 10, 100), unitLine(b, 10, 200))
	s.adjust(t, a.id, s.location, -5_000, 0)
	s.adjust(t, b.id, s.location, -5_000, 0)

	var plan preview
	s.cash(t, http.MethodGet, previewPath(purchase.ID), nil, s.owner, http.StatusOK, &plan)
	if plan.CanReverse || len(plan.Blockers) != 2 || len(plan.Balances) != 2 {
		t.Fatalf("preview = %+v", plan)
	}
	for _, balance := range plan.Balances {
		if balance.AvgCostAfter != nil || balance.QuantityAfter != "-5.000" {
			t.Fatalf("blocked balance = %+v", balance)
		}
	}

	model := s.problem(t, http.MethodPost, reversalPath(purchase.ID), map[string]any{"reason": "x"}, s.owner, http.StatusConflict)
	if model.Detail != "purchase cannot be reversed" || len(model.Errors) != 2 {
		t.Fatalf("problem = %+v", model)
	}
	products := map[any]bool{}
	for _, detail := range model.Errors {
		value, ok := detail.Value.(map[string]any)
		if !ok || detail.Location != "path.id" || detail.Message == "" || value["code"] != "insufficient_quantity" ||
			value["remedy"] != "cost_adjustment" || value["location_id"] != s.location.String() || value["batch_id"] != nil {
			t.Fatalf("detail = %+v", detail)
		}
		products[value["product_id"]] = true
	}
	if !products[a.id.String()] || !products[b.id.String()] {
		t.Fatalf("blocked products = %v", products)
	}
	if got := s.count(t, "purchase_reversals"); got != 0 {
		t.Fatalf("reversals = %d, want 0", got)
	}
}

func TestRepeatedReversal(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	purchase := s.buy(t, "FV-1", unitLine(p, 10, 100))

	model := s.problem(t, http.MethodPost, reversalPath(purchase.ID), map[string]any{"reason": "   "}, s.owner, http.StatusUnprocessableEntity)
	_ = requireDetail(t, model, "body.reason")
	s.reverse(t, purchase.ID)

	for _, model := range []huma.ErrorModel{
		s.problem(t, http.MethodPost, reversalPath(purchase.ID), map[string]any{"reason": "x"}, s.owner, http.StatusConflict),
		s.problem(t, http.MethodGet, previewPath(purchase.ID), nil, s.owner, http.StatusConflict),
	} {
		if model.Detail != "purchase is already reversed" || len(model.Errors) != 0 {
			t.Fatalf("problem = %+v", model)
		}
	}
	s.buy(t, "FV-1", unitLine(p, 10, 100))
}

func TestAdjustCostOverHTTP(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	s.buy(t, "FV-1", unitLine(p, 10, 100))

	var result CostAdjustmentBody
	s.cash(t, http.MethodPost, costPath, adjustment(p.id, "100", "120"), s.owner, http.StatusCreated, &result)
	if result.ID == uuid.Nil || result.ProductID != p.id || result.LocationID != s.location || result.BatchID != nil ||
		result.Quantity != "10.000" || result.AvgCostBefore != "100.000000" || result.AvgCostAfter != "120.000000" ||
		result.ValueDeltaCents != 20_000 || result.CreatedAt.IsZero() {
		t.Fatalf("adjustment = %+v", result)
	}

	// Repeating a request that succeeded, or any stale one, changes nothing.
	for _, body := range []map[string]any{adjustment(p.id, "100", "120"), adjustment(p.id, "99", "130")} {
		model := s.problem(t, http.MethodPost, costPath, body, s.owner, http.StatusConflict)
		detail := requireDetail(t, model, "body.expected_avg_cost")
		if value, ok := detail.Value.(map[string]any); !ok || value["current_avg_cost"] != "120.000000" {
			t.Fatalf("detail = %+v", detail)
		}
	}
	model := s.problem(t, http.MethodPost, costPath, adjustment(p.id, "120", "120"), s.owner, http.StatusUnprocessableEntity)
	_ = requireDetail(t, model, "body.new_unit_cost")

	s.cash(t, http.MethodPost, costPath, adjustment(p.id, "120", "0"), s.owner, http.StatusCreated, &result)
	if result.AvgCostAfter != "0.000000" || result.ValueDeltaCents != -120_000 {
		t.Fatalf("zero cost = %+v", result)
	}

	s.adjust(t, p.id, s.location, -10_000, 0)
	s.cash(t, http.MethodPost, costPath, adjustment(p.id, "0", "50"), s.owner, http.StatusCreated, &result)
	if result.Quantity != "0.000" || result.ValueDeltaCents != 0 {
		t.Fatalf("without stock = %+v", result)
	}

	never := s.product(t, "Sal")
	model = s.problem(t, http.MethodPost, costPath, adjustment(never.id, "0", "50"), s.owner, http.StatusNotFound)
	if model.Detail != "product has no stock balance there" {
		t.Fatalf("problem = %+v", model)
	}

	// The change in value must stay a safe JavaScript integer (both signs).
	bulk := s.product(t, "Azucar")
	s.adjust(t, bulk.id, s.location, 1_000_000_000, inventory.CostScale)
	movements := s.count(t, "inventory_movements")
	model = s.problem(t, http.MethodPost, costPath, adjustment(bulk.id, "1", "999999999999.999999"), s.owner, http.StatusUnprocessableEntity)
	_ = requireDetail(t, model, "body.new_unit_cost")
	if got := s.count(t, "inventory_movements"); got != movements {
		t.Fatalf("movements = %d, want %d", got, movements)
	}

	bulkDrop := s.product(t, "Sal fina")
	s.adjust(t, bulkDrop.id, s.location, 1_000_000_000, 999_999_999_999_999_999)
	movements = s.count(t, "inventory_movements")
	model = s.problem(t, http.MethodPost, costPath, adjustment(bulkDrop.id, "999999999999.999999", "0"), s.owner, http.StatusUnprocessableEntity)
	_ = requireDetail(t, model, "body.new_unit_cost")
	if got := s.count(t, "inventory_movements"); got != movements {
		t.Fatalf("movements = %d, want %d", got, movements)
	}
}

func TestAdjustCostOfOneLot(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner := cookies[auth.RoleOwner]
	lots := env.seedLots(t, owner)
	s := &costShop{catalogTestEnv: env, owner: owner}

	body := adjustment(lots.product, "100", "150")
	model := s.problem(t, http.MethodPost, costPath, body, owner, http.StatusConflict)
	_ = requireDetail(t, model, "body.batch_id")

	untracked := s.createProduct(t, owner, map[string]any{"name": "Sal"}).ID
	body = adjustment(untracked, "100", "150")
	body["batch_id"] = lots.soon
	model = s.problem(t, http.MethodPost, costPath, body, owner, http.StatusConflict)
	_ = requireDetail(t, model, "body.batch_id")

	foreign := s.createProduct(t, owner, map[string]any{"name": "Advil", "requires_lot": true}).ID
	body = adjustment(foreign, "100", "150")
	body["batch_id"] = lots.soon
	s.cash(t, http.MethodPost, costPath, body, owner, http.StatusNotFound, nil)

	body = adjustment(lots.product, "100", "150")
	body["batch_id"] = lots.soon
	var result CostAdjustmentBody
	s.cash(t, http.MethodPost, costPath, body, owner, http.StatusCreated, &result)
	if result.BatchID == nil || *result.BatchID != lots.soon || result.ValueDeltaCents != 50_000 {
		t.Fatalf("adjustment = %+v", result)
	}
	for _, b := range s.batches(t, owner, lots.product).Batches {
		want := "100.000000"
		if *b.BatchID == lots.soon {
			want = "150.000000"
		}
		if b.AvgCost == nil || *b.AvgCost != want {
			t.Fatalf("lot %s avg_cost = %v, want %s", *b.LotCode, b.AvgCost, want)
		}
	}
}

func TestAdjustCostDecimalValidation(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	s.buy(t, "FV-1", unitLine(p, 1, 100))
	s.adjust(t, p.id, s.location, -1_000, 0)

	for _, field := range []string{"new_unit_cost", "expected_avg_cost"} {
		for _, bad := range []any{"-1", "1e3", "NaN", "1,5", "1.1234567", "1234567890123", " 1", "", 5} {
			body := adjustment(p.id, "100", "120")
			body[field] = bad
			model := s.problem(t, http.MethodPost, costPath, body, s.owner, http.StatusUnprocessableEntity)
			_ = requireDetail(t, model, "body."+field)
		}
	}

	const highest = "999999999999.999999"
	s.cash(t, http.MethodPost, costPath, adjustment(p.id, "100", highest), s.owner, http.StatusCreated, nil)
	s.cash(t, http.MethodPost, costPath, adjustment(p.id, highest, "100"), s.owner, http.StatusCreated, nil)
}

func TestKardexOfCostCorrections(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	purchase := s.buy(t, "FV-1", unitLine(p, 10, 100))
	s.reverse(t, purchase.ID)
	// Reversing the only purchase restores the cost from before it.
	s.cash(t, http.MethodPost, costPath, adjustment(p.id, "0", "120"), s.owner, http.StatusCreated, nil)

	owner, _ := s.kardex(t, p.id, "", s.owner)
	if r := owner.Items[0].Reason; r == nil || *r != "cost was 123 pesos" {
		t.Fatalf("owner reason = %v", r)
	}
	if src := owner.Items[0].Source; src == nil || src.Type != "adjustment" || src.PurchaseID != nil {
		t.Fatalf("cost adjustment source = %+v, want nil purchase_id", src)
	}

	page, raw := s.kardex(t, p.id, "", s.cookies[auth.RoleWarehouse])
	if page.Total != owner.Total || len(page.Items) != len(owner.Items) {
		t.Fatalf("warehouse rows = %d of %d, want %d", len(page.Items), page.Total, owner.Total)
	}
	if strings.Contains(raw, `"cost":`) || strings.Contains(raw, "avg_cost_before") || strings.Contains(raw, "123 pesos") {
		t.Fatalf("warehouse response leaks costs: %s", raw)
	}
	if row := page.Items[0]; row.Type != "cost_adjustment" || row.Reason != nil {
		t.Fatalf("warehouse cost row = %+v", row)
	}
	if row := page.Items[1]; row.Type != "purchase_reversal" || row.Reason == nil {
		t.Fatalf("warehouse reversal row = %+v", row)
	}

	for _, tc := range []struct{ movementType, totalOut string }{
		{"cost_adjustment", "0.000"},
		{"purchase_reversal", "10.000"},
	} {
		page, _ := s.kardex(t, p.id, "?type="+tc.movementType, s.owner)
		if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Type != tc.movementType ||
			page.Summary.TotalIn != "0.000" || page.Summary.TotalOut != tc.totalOut || page.Summary.ClosingBalance != nil {
			got, _ := json.Marshal(page)
			t.Fatalf("type=%s: %s", tc.movementType, got)
		}
	}
}

func TestLotReversalPreviewAndBlockerOverHTTP(t *testing.T) {
	s := newCostShop(t)
	s.setLots(t, true)
	created := s.createProduct(t, s.owner, map[string]any{
		"name":         "Ibuprofeno",
		"requires_lot": true,
		"presentations": []map[string]any{
			{"name": "Unidad", "conversion_factor": "1", "sale_price_cents": 150_000, "tax_type": "exento", "tax_rate": "0"},
		},
	})
	p := costProduct{id: created.ID, presentation: created.Presentations[0].ID}
	expires := s.businessDay(t, 60)

	// Two lines on the same lot must collapse into one preview balance row.
	line1 := unitLine(p, 10, 100)
	line1["lot_code"], line1["expires_on"] = "LOT-A1", expires
	line2 := unitLine(p, 5, 200)
	line2["lot_code"], line2["expires_on"] = "LOT-A1", expires
	purchase := s.buy(t, "FV-LOT-1", line1, line2)
	if len(purchase.Items) != 2 || purchase.Items[0].BatchID == nil {
		t.Fatalf("purchase items = %+v", purchase.Items)
	}
	batchID := *purchase.Items[0].BatchID

	var plan preview
	s.cash(t, http.MethodGet, previewPath(purchase.ID), nil, s.owner, http.StatusOK, &plan)
	if !plan.CanReverse || len(plan.Blockers) != 0 || len(plan.Balances) != 1 {
		t.Fatalf("lot preview = %+v", plan)
	}
	b := plan.Balances[0]
	if b.BatchID == nil || *b.BatchID != batchID || b.LotCode == nil || *b.LotCode != "LOT-A1" ||
		b.ProductName != "Ibuprofeno" || b.QuantityBefore != "15.000" || b.QuantityAfter != "0.000" {
		t.Fatalf("lot preview balance = %+v", b)
	}

	// Remove 5 units from the lot so the reversal is blocked with batch_id reported.
	ctx := auth.WithPrincipal(s.ctx, auth.Principal{TenantID: s.tenantA, UserID: s.ownerAID, Role: auth.RoleOwner})
	reason := "conteo"
	if err := database.WithTenant(ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		_, err := inventory.ApplyMovements(ctx, tx, inventory.Source{Type: inventory.SourceAdjustment}, []inventory.Movement{{
			LocationID: s.location, ProductID: p.id, BatchID: &batchID,
			Type: inventory.MovementAdjustmentOut, QtyMilli: -5_000, Reason: &reason,
		}})
		return err
	}); err != nil {
		t.Fatalf("adjust lot stock: %v", err)
	}

	s.cash(t, http.MethodGet, previewPath(purchase.ID), nil, s.owner, http.StatusOK, &plan)
	if plan.CanReverse || len(plan.Blockers) != 1 || plan.Blockers[0].BatchID == nil || *plan.Blockers[0].BatchID != batchID {
		t.Fatalf("blocked lot preview = %+v", plan)
	}

	model := s.problem(t, http.MethodPost, reversalPath(purchase.ID), map[string]any{"reason": "undo"}, s.owner, http.StatusConflict)
	detail := requireDetail(t, model, "path.id")
	value, ok := detail.Value.(map[string]any)
	if !ok || value["code"] != "insufficient_quantity" || value["batch_id"] != batchID.String() {
		t.Fatalf("blocked lot detail = %+v", detail)
	}
}
