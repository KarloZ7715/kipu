package httpapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

const (
	adjustPath   = "/inventory/adjustments"
	countPath    = "/inventory/counts"
	disposalPath = "/inventory/batch-disposals"
)

func stockBody(product uuid.UUID, fields map[string]any) map[string]any {
	body := map[string]any{"id": uuid.New(), "product_id": product}
	for k, v := range fields {
		body[k] = v
	}
	return body
}

func stockAdjustment(product uuid.UUID, typ, quantity, code string) map[string]any {
	return stockBody(product, map[string]any{"type": typ, "quantity": quantity, "reason_code": code})
}

func counted(product uuid.UUID, quantity string, version *uuid.UUID) map[string]any {
	return stockBody(product, map[string]any{"counted_quantity": quantity, "stock_version": version})
}

func with(body map[string]any, fields map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range body {
		out[k] = v
	}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

// onlyBalance returns the single balance of a product.
func (s *costShop) onlyBalance(t *testing.T, product uuid.UUID) ProductBatchBody {
	t.Helper()
	balances := s.batches(t, s.owner, product).Batches
	if len(balances) != 1 {
		t.Fatalf("balances = %+v, want one", balances)
	}
	return balances[0]
}

// noCosts fails when a response names any cost field.
func noCosts(t *testing.T, raw string) {
	t.Helper()
	if strings.Contains(raw, "cost") {
		t.Errorf("response has cost fields: %s", raw)
	}
}

func TestManualStockAdjustments(t *testing.T) {
	s := newCostShop(t)
	product := s.createProduct(t, s.owner, map[string]any{"allow_negative_stock": true}).ID

	// Stock that enters without any cost stays at zero.
	first := stockAdjustment(product, "adjustment_in", "10", "count_error")
	var got StockAdjustmentBody
	noCosts(t, s.cash(t, http.MethodPost, adjustPath, first, s.owner, http.StatusCreated, &got))
	if got.BalanceBefore != "0.000" || got.BalanceAfter != "10.000" || got.Quantity != "10.000" || got.AuthorizedBy != nil {
		t.Fatalf("adjustment = %+v", got)
	}
	if avg := s.onlyBalance(t, product).AvgCost; avg == nil || *avg != "0.000000" {
		t.Errorf("avg_cost = %v, want 0", avg)
	}

	other := with(stockAdjustment(product, "adjustment_out", "3", "other"), map[string]any{"note": "  "})
	_ = requireDetail(t, s.problem(t, http.MethodPost, adjustPath, other, s.owner, http.StatusUnprocessableEntity), "body.note")
	other["note"] = " Muestra "
	s.cash(t, http.MethodPost, adjustPath, other, s.owner, http.StatusCreated, &got)
	if got.Note == nil || *got.Note != "Muestra" || got.BalanceAfter != "7.000" {
		t.Errorf("adjustment = %+v, want the trimmed note and 7 left", got)
	}

	// A product that allows negative stock still cannot be adjusted below zero.
	for _, body := range []map[string]any{
		stockAdjustment(product, "adjustment_out", "7.001", "count_error"),
		stockAdjustment(product, "writeoff", "8", "theft"),
	} {
		detail := requireDetail(t, s.problem(t, http.MethodPost, adjustPath, body, s.owner, http.StatusConflict), "body.quantity")
		if value, _ := detail.Value.(map[string]any); value["available"] != "7.000" {
			t.Errorf("available = %v, want 7.000", detail.Value)
		}
	}

	last := stockAdjustment(product, "writeoff", "7", "damage")
	s.cash(t, http.MethodPost, adjustPath, last, s.cookies[auth.RoleAdmin], http.StatusCreated, &got)

	// A replay returns the recorded movement, even with no stock left.
	var again StockAdjustmentBody
	s.cash(t, http.MethodPost, adjustPath, last, s.cookies[auth.RoleAdmin], http.StatusOK, &again)
	if again.ID != got.ID || again.BalanceBefore != "7.000" || again.BalanceAfter != "0.000" || !again.CreatedAt.Equal(got.CreatedAt) {
		t.Errorf("replay = %+v, want %+v", again, got)
	}
	for name, change := range map[string]map[string]any{
		"quantity": {"quantity": "6"}, "reason": {"reason_code": "theft"}, "note": {"note": "x"},
	} {
		model := s.problem(t, http.MethodPost, adjustPath, with(last, change), s.cookies[auth.RoleAdmin], http.StatusConflict)
		if len(model.Errors) != 1 || model.Errors[0].Location != "body.id" {
			t.Errorf("changed %s = %+v, want a conflict at body.id", name, model)
		}
	}
	// Another author is other content.
	_ = requireDetail(t, s.problem(t, http.MethodPost, adjustPath, last, s.owner, http.StatusConflict), "body.id")

	for _, tt := range []struct{ typ, code, at string }{
		{"adjustment_in", "damage", "body.reason_code"},
		{"writeoff", "count_error", "body.reason_code"},
		{"writeoff", "other", "body.reason_code"},
		{"writeoff", "expired", "body.reason_code"},
	} {
		body := with(stockAdjustment(product, tt.typ, "1", tt.code), map[string]any{"note": "x"})
		_ = requireDetail(t, s.problem(t, http.MethodPost, adjustPath, body, s.owner, http.StatusUnprocessableEntity), tt.at)
	}

	page, _ := s.kardex(t, product, "", s.owner)
	if newest := page.Items[0]; newest.ReasonCode == nil || *newest.ReasonCode != "damage" || newest.AuthorizedByName != nil {
		t.Errorf("kardex row = %+v, want the reason code and no supervisor", newest)
	}
}

func TestAdjustmentKeepsTheAverageCost(t *testing.T) {
	s := newCostShop(t)
	p := s.product(t, "Arroz")
	s.buy(t, "F-1", unitLine(p, 10, 1200))

	noCosts(t, s.cash(t, http.MethodPost, adjustPath, with(stockAdjustment(p.id, "adjustment_in", "5", "count_error"),
		map[string]any{"approval": map[string]any{"user_id": s.setSupervisorPIN(t, s.owner), "pin": supervisorPIN}}),
		s.cookies[auth.RoleWarehouse], http.StatusCreated, nil))
	if b := s.onlyBalance(t, p.id); b.Quantity != "15.000" || *b.AvgCost != "1200.000000" {
		t.Errorf("balance = %+v, want 15 at 1200", b)
	}
}

func TestWarehouseAdjustmentNeedsASupervisor(t *testing.T) {
	s := newCostShop(t)
	warehouse := s.cookies[auth.RoleWarehouse]
	product := s.createProduct(t, s.owner, nil).ID
	supervisor := s.setSupervisorPIN(t, s.owner)
	approval := map[string]any{"user_id": supervisor, "pin": supervisorPIN}
	wrong := map[string]any{"user_id": supervisor, "pin": "000000"}
	valid := stockAdjustment(product, "adjustment_in", "2", "count_error")

	s.cash(t, http.MethodPost, adjustPath, valid, warehouse, http.StatusForbidden, nil)
	s.cash(t, http.MethodPost, adjustPath, with(valid, map[string]any{"approval": wrong}), warehouse, http.StatusForbidden, nil)

	var got StockAdjustmentBody
	s.cash(t, http.MethodPost, adjustPath, with(valid, map[string]any{"approval": approval}), warehouse, http.StatusCreated, &got)
	if got.AuthorizedBy == nil || *got.AuthorizedBy != supervisor || got.CreatedBy != s.me(t, warehouse).UserID {
		t.Errorf("adjustment = %+v, want it authorized by %s", got, supervisor)
	}
	s.cash(t, http.MethodPost, adjustPath, with(valid, map[string]any{"approval": approval}), warehouse, http.StatusOK, nil)
	page, _ := s.kardex(t, product, "", s.owner)
	if name := page.Items[0].AuthorizedByName; name == nil || *name != "Tenant A SAS owner" {
		t.Errorf("authorized_by_name = %v", name)
	}

	// Invalid requests never count against the PIN.
	for _, tt := range []struct {
		change map[string]any
		want   int
	}{
		{map[string]any{"quantity": "0"}, http.StatusUnprocessableEntity},
		{map[string]any{"reason_code": "damage"}, http.StatusUnprocessableEntity},
		{map[string]any{"reason_code": "other"}, http.StatusUnprocessableEntity},
		{map[string]any{"location_id": uuid.New()}, http.StatusUnprocessableEntity},
		{map[string]any{"product_id": uuid.New()}, http.StatusNotFound},
		{map[string]any{"batch_id": uuid.New()}, http.StatusConflict},
		{map[string]any{"type": "writeoff", "reason_code": "damage", "batch_id": uuid.New()}, http.StatusConflict},
	} {
		body := with(with(valid, map[string]any{"id": uuid.New(), "approval": wrong}), tt.change)
		s.cash(t, http.MethodPost, adjustPath, body, warehouse, tt.want, nil)
	}
	next := with(stockAdjustment(product, "adjustment_in", "1", "count_error"), map[string]any{"approval": wrong})
	for range auth.PINMaxAttempts {
		s.cash(t, http.MethodPost, adjustPath, next, warehouse, http.StatusForbidden, nil)
	}
	s.cash(t, http.MethodPost, adjustPath, with(next, map[string]any{"approval": approval}), warehouse, http.StatusTooManyRequests, nil)

	// Owners and admins need no PIN, and theirs is ignored.
	s.cash(t, http.MethodPost, adjustPath, next, s.owner, http.StatusCreated, &got)
	if got.AuthorizedBy != nil {
		t.Errorf("authorized_by = %v, want none for an owner", got.AuthorizedBy)
	}
}

func TestStockCounts(t *testing.T) {
	s := newCostShop(t)
	warehouse := s.cookies[auth.RoleWarehouse]
	p := s.product(t, "Arroz")
	if b := s.batches(t, warehouse, p.id).Batches; len(b) != 0 {
		t.Fatalf("balances of a new product = %+v, want none", b)
	}

	// Counting nothing where there was nothing records no movement.
	empty := counted(p.id, "0", nil)
	var got StockCountBody
	noCosts(t, s.cash(t, http.MethodPost, countPath, empty, warehouse, http.StatusCreated, &got))
	if got.Difference != "0.000" || got.MovementID != nil || got.StockVersion != nil {
		t.Fatalf("empty count = %+v", got)
	}
	missing := counted(p.id, "1", nil)
	delete(missing, "stock_version")
	s.cash(t, http.MethodPost, countPath, missing, warehouse, http.StatusUnprocessableEntity, nil)

	// A warehouse user counts without a PIN.
	found := with(counted(p.id, "5", nil), map[string]any{"note": "Estante 3"})
	s.cash(t, http.MethodPost, countPath, found, warehouse, http.StatusCreated, &got)
	if got.SystemQuantity != "0.000" || got.Difference != "5.000" || got.MovementID == nil || *got.StockVersion != *got.MovementID {
		t.Fatalf("count = %+v", got)
	}
	version := s.onlyBalance(t, p.id).StockVersion
	if version == nil || *version != *got.StockVersion {
		t.Fatalf("stock_version = %v, want %v", version, got.StockVersion)
	}

	stale := func(body map[string]any, quantity string) {
		t.Helper()
		detail := requireDetail(t, s.problem(t, http.MethodPost, countPath, body, warehouse, http.StatusConflict), "body.stock_version")
		value, _ := detail.Value.(map[string]any)
		current := s.onlyBalance(t, p.id).StockVersion
		if value["current_quantity"] != quantity || value["stock_version"] != current.String() {
			t.Errorf("value = %v, want %s at %v", detail.Value, quantity, current)
		}
	}
	stale(counted(p.id, "5", nil), "5.000")

	// Two out and two in leave the quantity as it was, but not the version.
	s.adjust(t, p.id, s.location, -2_000, 0)
	s.adjust(t, p.id, s.location, 2_000, 900*inventory.CostScale)
	stale(counted(p.id, "5", version), "5.000")

	// A cost correction changes no quantity, so the count still applies.
	version = s.onlyBalance(t, p.id).StockVersion
	s.cash(t, http.MethodPost, costPath, map[string]any{
		"product_id": p.id, "new_unit_cost": "777", "expected_avg_cost": *s.onlyBalance(t, p.id).AvgCost, "reason": "error",
	}, s.owner, http.StatusCreated, nil)
	reread := s.onlyBalance(t, p.id).StockVersion
	if reread == nil || *reread != *version {
		t.Fatalf("stock_version after a cost correction = %v, want %v", reread, version)
	}
	short := counted(p.id, "3", reread)
	s.cash(t, http.MethodPost, countPath, short, warehouse, http.StatusCreated, &got)
	if got.Difference != "-2.000" || got.SystemQuantity != "5.000" {
		t.Errorf("count = %+v, want 2 missing", got)
	}
	if b := s.onlyBalance(t, p.id); b.Quantity != "3.000" || *b.AvgCost != "777.000000" {
		t.Errorf("balance = %+v, want 3 at 777", b)
	}

	// Replays return what was recorded, whatever happened since.
	var again StockCountBody
	s.cash(t, http.MethodPost, countPath, found, warehouse, http.StatusOK, &again)
	if again.Difference != "5.000" || again.MovementID == nil || *again.StockVersion != *again.MovementID {
		t.Errorf("replay = %+v", again)
	}
	s.cash(t, http.MethodPost, countPath, empty, warehouse, http.StatusOK, &again)
	if again.MovementID != nil || again.StockVersion != nil {
		t.Errorf("replay without difference = %+v", again)
	}
	_ = requireDetail(t, s.problem(t, http.MethodPost, countPath, with(empty, map[string]any{"stock_version": uuid.New()}),
		warehouse, http.StatusConflict), "body.id")

	// A count without difference keeps and returns the version it named.
	current := s.onlyBalance(t, p.id)
	matching := counted(p.id, current.Quantity, current.StockVersion)
	s.cash(t, http.MethodPost, countPath, matching, warehouse, http.StatusCreated, nil)
	s.cash(t, http.MethodPost, countPath, matching, warehouse, http.StatusOK, &again)
	if again.MovementID != nil || again.StockVersion == nil || *again.StockVersion != *current.StockVersion {
		t.Errorf("replay without difference = %+v, want version %v", again, current.StockVersion)
	}
	for _, other := range []any{nil, uuid.New()} {
		_ = requireDetail(t, s.problem(t, http.MethodPost, countPath, with(matching, map[string]any{"stock_version": other}),
			warehouse, http.StatusConflict), "body.id")
	}
	_ = requireDetail(t, s.problem(t, http.MethodPost, countPath, with(found, map[string]any{"counted_quantity": "6"}),
		warehouse, http.StatusConflict), "body.id")
	_ = requireDetail(t, s.problem(t, http.MethodPost, countPath, found, s.owner, http.StatusConflict), "body.id")

	// An inactive product can still be counted, to clear what is left.
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, "UPDATE products SET is_active = false WHERE id = $1", p.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.cash(t, http.MethodPost, countPath, counted(p.id, "0", s.onlyBalance(t, p.id).StockVersion), s.owner, http.StatusCreated, nil)

	var list struct {
		Items []ListedStockCountBody `json:"items"`
		Total int64                  `json:"total"`
	}
	noCosts(t, s.cash(t, http.MethodGet, countPath, nil, warehouse, http.StatusOK, &list))
	if list.Total != 5 || len(list.Items) != 5 {
		t.Fatalf("counts = %+v, want 5", list)
	}
	s.cash(t, http.MethodGet, countPath+"?only_differences=true&limit=2&location_id="+s.location.String(), nil, s.owner, http.StatusOK, &list)
	if list.Total != 3 || len(list.Items) != 2 {
		t.Errorf("differences = %+v, want 3 in pages of 2", list)
	}
	if c := list.Items[0]; c.ProductName != "Arroz" || c.BaseUnit != "unit" || c.LocationName != "Main" || c.CreatedByName == "" {
		t.Errorf("listed count = %+v", c)
	}
	page, _ := s.kardex(t, p.id, "?type=adjustment_out", s.owner)
	source := page.Items[0].Source
	if source == nil || source.Type != "count" || source.ID == nil || *page.Items[0].ReasonCode != "count_error" {
		t.Errorf("kardex row = %+v, want a count", page.Items[0])
	}

	// Another business sees none of it.
	s.cash(t, http.MethodGet, countPath, nil, s.other, http.StatusOK, &list)
	if list.Total != 0 {
		t.Errorf("tenant B counts = %+v", list)
	}
}

func TestLotStockAdjustmentsAndCounts(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	owner, warehouse := cookies[auth.RoleOwner], cookies[auth.RoleWarehouse]
	shop := &costShop{catalogTestEnv: env, cookies: cookies, owner: owner}
	lots := env.seedLots(t, owner)

	version := func(batch uuid.UUID) *uuid.UUID {
		t.Helper()
		balances := env.batches(t, owner, lots.product).Batches
		i := slices.IndexFunc(balances, func(b ProductBatchBody) bool { return *b.BatchID == batch })
		return balances[i].StockVersion
	}
	refused := func(path string, body map[string]any) {
		t.Helper()
		_ = requireDetail(t, shop.problem(t, http.MethodPost, path, body, owner, http.StatusConflict), "body.batch_id")
	}

	// Lot stock is written off only through a batch disposal.
	writeoff := stockAdjustment(lots.product, "writeoff", "1", "damage")
	refused(adjustPath, writeoff)
	refused(adjustPath, with(writeoff, map[string]any{"batch_id": lots.soon}))
	refused(adjustPath, with(stockAdjustment(lots.product, "adjustment_out", "1", "count_error"),
		map[string]any{"batch_id": lots.expired}))
	refused(countPath, with(counted(lots.product, "4", version(lots.expired)), map[string]any{"batch_id": lots.expired}))
	env.cash(t, http.MethodPost, adjustPath, with(stockAdjustment(lots.product, "adjustment_out", "1", "count_error"),
		map[string]any{"batch_id": lots.soon}), owner, http.StatusCreated, nil)
	env.cash(t, http.MethodPost, countPath, with(counted(lots.product, "6", version(lots.expired)),
		map[string]any{"batch_id": lots.expired}), warehouse, http.StatusCreated, nil)

	supervisor := env.setSupervisorPIN(t, owner)
	disposal := func(fields map[string]any) map[string]any {
		body := lots.disposal(supervisor, fields)
		delete(body, "reason")
		return with(body, fields)
	}
	_ = requireDetail(t, shop.problem(t, http.MethodPost, disposalPath, disposal(nil), warehouse, http.StatusUnprocessableEntity), "body.reason")
	_ = requireDetail(t, shop.problem(t, http.MethodPost, disposalPath,
		disposal(map[string]any{"kind": "supplier_return", "reason_code": "damage", "reason": "x"}),
		warehouse, http.StatusUnprocessableEntity), "body.reason_code")

	// Only an expired lot is written off as expired.
	_ = requireDetail(t, shop.problem(t, http.MethodPost, disposalPath,
		disposal(map[string]any{"reason_code": "expired", "batch_id": lots.soon}),
		warehouse, http.StatusUnprocessableEntity), "body.reason_code")

	var got BatchDisposalBody
	env.cash(t, http.MethodPost, disposalPath, disposal(map[string]any{"reason_code": "expired"}), warehouse, http.StatusCreated, &got)
	if got.Reason != nil || got.ReasonCode == nil || *got.ReasonCode != "expired" {
		t.Errorf("disposal = %+v, want only a reason code", got)
	}
	page, _ := shop.kardex(t, lots.product, "?type=writeoff", owner)
	if m := page.Items[0]; m.Reason != nil || *m.ReasonCode != "expired" || m.AuthorizedByName == nil {
		t.Errorf("kardex row = %+v", m)
	}
}

func TestStockAlerts(t *testing.T) {
	s := newCostShop(t)
	warehouse := s.cookies[auth.RoleWarehouse]
	s.setLots(t, true)
	withMinimum := func(name, minimum string, fields map[string]any) uuid.UUID {
		t.Helper()
		body := map[string]any{"name": name, "min_stock": minimum}
		return s.createProduct(t, s.owner, with(body, fields)).ID
	}
	withMinimum("Never stocked", "5", nil)
	withMinimum("No minimum", "0", nil)
	half := withMinimum("Half", "10", nil)
	s.adjust(t, half, s.location, 5_000, inventory.CostScale)
	plenty := withMinimum("Plenty", "2", nil)
	s.adjust(t, plenty, s.location, 3_000, inventory.CostScale)

	// Expired stock is not sellable.
	lotted := withMinimum("Lotted", "4", map[string]any{"requires_lot": true})
	s.cash(t, http.MethodPost, "/purchases", map[string]any{
		"supplier_id": s.supplier, "supplier_invoice_number": "L-1", "purchased_on": s.businessDay(t, -2),
		"items": []any{map[string]any{
			"presentation_id": s.presentation(t, lotted), "quantity": "3", "unit_cost_cents": 100,
			"lot_code": "A", "expires_on": s.businessDay(t, 5),
		}},
	}, s.owner, http.StatusCreated, nil)
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		// Lots are immutable, so an expired one is added rather than aged.
		_, err := tx.Exec(s.ctx, `WITH lot AS (
			INSERT INTO inventory_batches (tenant_id, product_id, lot_code, expires_on, created_by)
			VALUES ($1, $2, 'OLD', business_date(now()) - 1, $3) RETURNING id)
			INSERT INTO stock_balances (tenant_id, location_id, product_id, batch_id, quantity)
			SELECT $1, $4, $2, id, 7 FROM lot`, s.tenantA, lotted, s.ownerAID, s.location)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// The reversed purchase is not the last one.
	negative := s.product(t, "Negative")
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, "UPDATE products SET min_stock = 3, allow_negative_stock = true, is_active = true WHERE id = $1", negative.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var kept PurchaseDetailBody
	s.cash(t, http.MethodPost, "/purchases", map[string]any{
		"supplier_id": s.supplier, "supplier_invoice_number": "N-1",
		"purchased_on": s.businessDay(t, -3), "items": []any{unitLine(negative, 2, 100)},
	}, s.owner, http.StatusCreated, &kept)
	s.reverse(t, s.buy(t, "N-2", unitLine(negative, 1, 100)).ID)
	s.adjust(t, negative.id, s.location, -3_000, 0)
	s.adjust(t, negative.id, s.location, -1_000, 0)

	var low struct {
		Items []LowStockBody `json:"items"`
		Total int64          `json:"total"`
	}
	noCosts(t, s.cash(t, http.MethodGet, "/inventory/low-stock", nil, warehouse, http.StatusOK, &low))
	var names []string
	for _, item := range low.Items {
		names = append(names, item.ProductName)
	}
	// Furthest below the minimum first: 0/5, 3/4 comes after 5/10.
	if want := []string{"Never stocked", "Half", "Lotted"}; low.Total != 3 || !slices.Equal(names, want) {
		t.Fatalf("low stock = %v (total %d), want %v", names, low.Total, want)
	}
	if got := low.Items[2]; got.Sellable != "3.000" || got.Expired != "7.000" || got.MinStock != "4.000" {
		t.Errorf("lotted = %+v", got)
	}

	var below struct {
		Items []NegativeStockBody `json:"items"`
		Total int64               `json:"total"`
	}
	noCosts(t, s.cash(t, http.MethodGet, "/inventory/negative-stock?location_id="+s.location.String(), nil, warehouse, http.StatusOK, &below))
	if below.Total != 1 || len(below.Items) != 1 {
		t.Fatalf("negative stock = %+v", below)
	}
	item := below.Items[0]
	if item.Quantity != "-2.000" || item.Since == nil || item.LastPurchase == nil ||
		item.LastPurchase.PurchaseID != kept.ID || item.LastPurchase.SupplierName != "Mayorista" ||
		item.LastPurchase.PurchasedOn != s.businessDay(t, -3) {
		t.Errorf("negative stock = %+v (%+v), want -2 since the crossing, bought in %s", item, item.LastPurchase, kept.ID)
	}

	var alerts struct {
		Negative int64 `json:"negative_count"`
		Low      int64 `json:"low_count"`
		Minimum  int64 `json:"products_with_min_stock"`
	}
	s.cash(t, http.MethodGet, "/inventory/stock-alerts", nil, warehouse, http.StatusOK, &alerts)
	if alerts.Negative != 1 || alerts.Low != 3 || alerts.Minimum != 5 {
		t.Errorf("alerts = %+v", alerts)
	}
	s.cash(t, http.MethodGet, "/inventory/stock-alerts", nil, s.other, http.StatusOK, &alerts)
	if alerts.Negative != 0 || alerts.Low != 0 || alerts.Minimum != 0 {
		t.Errorf("tenant B alerts = %+v", alerts)
	}
}

// expired_count must equal the expired rows of GET /inventory/expiring-batches.
func TestStockAlertsExpiredCount(t *testing.T) {
	s := newCostShop(t)
	s.setLots(t, true)
	warehouse := s.cookies[auth.RoleWarehouse]
	second := s.addLocation(t, "Second")
	tracked := func(name string) uuid.UUID {
		t.Helper()
		return s.createProduct(t, s.owner, map[string]any{"name": name, "requires_lot": true}).ID
	}
	// lot registers a lot that expires `days` from the business date, with a
	// balance at each location given.
	lot := func(product uuid.UUID, code string, days int, balances map[uuid.UUID]int) {
		t.Helper()
		id := uuid.New()
		if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
			if _, err := tx.Exec(s.ctx, `INSERT INTO inventory_batches (tenant_id, id, product_id, lot_code, expires_on, created_by)
				VALUES ($1, $2, $3, $4, business_date(now()) + $5::integer, $6)`,
				s.tenantA, id, product, code, days, s.ownerAID); err != nil {
				return err
			}
			for location, quantity := range balances {
				if _, err := tx.Exec(s.ctx, `INSERT INTO stock_balances (tenant_id, location_id, product_id, batch_id, quantity)
					VALUES ($1, $2, $3, $4, $5)`, s.tenantA, location, product, id, quantity); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want int64) {
		t.Helper()
		var alerts struct {
			Expired int64 `json:"expired_count"`
		}
		s.cash(t, http.MethodGet, "/inventory/stock-alerts", nil, warehouse, http.StatusOK, &alerts)
		var page struct {
			Items []ExpiringBatchBody `json:"items"`
		}
		s.cash(t, http.MethodGet, "/inventory/expiring-batches?within_days=0", nil, warehouse, http.StatusOK, &page)
		var listed int64
		for _, item := range page.Items {
			if item.DaysLeft < 0 {
				listed++
			}
		}
		if alerts.Expired != want || listed != want {
			t.Errorf("expired_count = %d, listed = %d, want %d", alerts.Expired, listed, want)
		}
	}

	check(0)
	active := tracked("Active")
	lot(active, "OLD", -1, map[uuid.UUID]int{s.location: 4, second: 2})
	lot(active, "EMPTY", -30, map[uuid.UUID]int{s.location: 0})
	// A lot is sellable through the whole of its expiry date.
	lot(active, "TODAY", 0, map[uuid.UUID]int{s.location: 5})
	lot(active, "LATER", 40, map[uuid.UUID]int{s.location: 5})
	check(2)

	// Inactive products keep their expired stock on the list, so they count.
	inactive := tracked("Inactive")
	lot(inactive, "GONE", -2, map[uuid.UUID]int{s.location: 1})
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, "UPDATE products SET is_active = false WHERE id = $1", inactive)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check(3)

	var other struct {
		Expired int64 `json:"expired_count"`
	}
	s.cash(t, http.MethodGet, "/inventory/stock-alerts", nil, s.other, http.StatusOK, &other)
	if other.Expired != 0 {
		t.Errorf("tenant B expired_count = %d, want 0", other.Expired)
	}
}

func TestReplaysOutliveLotTrackingChanges(t *testing.T) {
	s := newCostShop(t)
	s.setLots(t, true)
	product := s.createProduct(t, s.owner, nil).ID
	track := func(requiresLot bool) {
		t.Helper()
		s.cash(t, http.MethodPut, "/products/"+product.String()+"/lot-tracking",
			map[string]any{"requires_lot": requiresLot, "is_medicine": false}, s.owner, http.StatusOK, nil)
	}
	replay := func(path string, body map[string]any) {
		t.Helper()
		s.cash(t, http.MethodPost, path, body, s.owner, http.StatusOK, nil)
		_ = requireDetail(t, s.problem(t, http.MethodPost, path, with(body, map[string]any{"note": "otra"}),
			s.owner, http.StatusConflict), "body.id")
	}

	in := stockAdjustment(product, "adjustment_in", "2", "count_error")
	s.cash(t, http.MethodPost, adjustPath, in, s.owner, http.StatusCreated, nil)
	out := stockAdjustment(product, "writeoff", "2", "damage")
	s.cash(t, http.MethodPost, adjustPath, out, s.owner, http.StatusCreated, nil)
	count := counted(product, "0", s.onlyBalance(t, product).StockVersion)
	s.cash(t, http.MethodPost, countPath, count, s.owner, http.StatusCreated, nil)

	// Recorded without a lot, repeated once the product requires one.
	track(true)
	replay(adjustPath, in)
	replay(adjustPath, out)
	replay(countPath, count)

	lot := uuid.New()
	if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, `INSERT INTO inventory_batches (tenant_id, id, product_id, lot_code, expires_on, created_by)
			VALUES ($1, $2, $3, 'A', business_date(now()) + 30, $4)`, s.tenantA, lot, product, s.ownerAID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	inLot := with(stockAdjustment(product, "adjustment_in", "1", "count_error"), map[string]any{"batch_id": lot})
	s.cash(t, http.MethodPost, adjustPath, inLot, s.owner, http.StatusCreated, nil)
	outLot := with(stockAdjustment(product, "adjustment_out", "1", "count_error"), map[string]any{"batch_id": lot})
	s.cash(t, http.MethodPost, adjustPath, outLot, s.owner, http.StatusCreated, nil)
	lotVersion := s.batches(t, s.owner, product).Batches[0].StockVersion
	lotCount := with(counted(product, "0", lotVersion), map[string]any{"batch_id": lot})
	s.cash(t, http.MethodPost, countPath, lotCount, s.owner, http.StatusCreated, nil)

	// Recorded in a lot, repeated once the product no longer takes one.
	track(false)
	replay(adjustPath, inLot)
	replay(countPath, lotCount)
}

func TestAdjustmentReplayComparesProductAndLocation(t *testing.T) {
	s := newCostShop(t)
	product := s.createProduct(t, s.owner, nil).ID
	another := s.createProduct(t, s.owner, map[string]any{"name": "Otro"}).ID
	elsewhere := s.addLocation(t, "Bodega")
	body := with(stockAdjustment(product, "adjustment_in", "1", "count_error"), map[string]any{"location_id": s.location})
	s.cash(t, http.MethodPost, adjustPath, body, s.owner, http.StatusCreated, nil)
	s.cash(t, http.MethodPost, adjustPath, body, s.owner, http.StatusOK, nil)
	for _, change := range []map[string]any{{"product_id": another}, {"location_id": elsewhere}} {
		_ = requireDetail(t, s.problem(t, http.MethodPost, adjustPath, with(body, change), s.owner, http.StatusConflict), "body.id")
	}
}

func TestStockAlertEdges(t *testing.T) {
	s := newCostShop(t)
	elsewhere := s.addLocation(t, "Bodega")
	withMinimum := func(name string) uuid.UUID {
		t.Helper()
		return s.createProduct(t, s.owner, map[string]any{"name": name, "min_stock": "5", "allow_negative_stock": true}).ID
	}
	deactivate := func(product uuid.UUID) {
		t.Helper()
		if err := database.WithTenant(s.ctx, s.tx, s.tenantA, func(tx pgx.Tx) error {
			_, err := tx.Exec(s.ctx, "UPDATE products SET is_active = false WHERE id = $1", product)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	atMinimum := withMinimum("At minimum")
	s.adjust(t, atMinimum, s.location, 5_000, inventory.CostScale)
	inactiveLow := withMinimum("Inactive low")
	s.adjust(t, inactiveLow, s.location, 1_000, inventory.CostScale)
	deactivate(inactiveLow)
	negative := withMinimum("Inactive negative")
	s.adjust(t, negative, s.location, -1_000, 0)
	s.adjust(t, negative, elsewhere, -2_000, 0)
	deactivate(negative)

	var low struct {
		Items []LowStockBody `json:"items"`
		Total int64          `json:"total"`
	}
	s.cash(t, http.MethodGet, "/inventory/low-stock", nil, s.owner, http.StatusOK, &low)
	if low.Total != 1 || len(low.Items) != 1 || low.Items[0].ProductID != atMinimum {
		t.Errorf("low stock = %+v, want only the active product at its minimum", low)
	}

	var below struct {
		Items []NegativeStockBody `json:"items"`
		Total int64               `json:"total"`
	}
	s.cash(t, http.MethodGet, "/inventory/negative-stock", nil, s.owner, http.StatusOK, &below)
	if below.Total != 2 || len(below.Items) != 2 || below.Items[0].ProductID != negative || below.Items[0].IsActive {
		t.Errorf("negative stock = %+v, want the inactive product at both locations", below)
	}
	s.cash(t, http.MethodGet, "/inventory/negative-stock?location_id="+s.location.String(), nil, s.owner, http.StatusOK, &below)
	if below.Total != 1 || len(below.Items) != 1 || below.Items[0].LocationID != s.location {
		t.Errorf("negative stock at one location = %+v", below)
	}

	var alerts struct {
		Negative int64 `json:"negative_count"`
		Low      int64 `json:"low_count"`
	}
	s.cash(t, http.MethodGet, "/inventory/stock-alerts", nil, s.owner, http.StatusOK, &alerts)
	if alerts.Negative != 2 || alerts.Low != 1 {
		t.Errorf("alerts = %+v, want 2 negative and 1 low", alerts)
	}
}

// presentation adds a sale presentation of one base unit to a product.
func (s *costShop) presentation(t *testing.T, product uuid.UUID) uuid.UUID {
	t.Helper()
	var p PresentationBody
	s.cash(t, http.MethodPost, "/products/"+product.String()+"/presentations", map[string]any{
		"name": "Unidad", "conversion_factor": "1", "sale_price_cents": 1000, "tax_type": "exento", "tax_rate": "0",
	}, s.owner, http.StatusCreated, &p)
	return p.ID
}

func TestCashierCannotUseStockEndpoints(t *testing.T) {
	env, cookies, _ := setupCatalogTest(t)
	cashier := cookies[auth.RoleCashier]
	env.addLocation(t, "Main")
	id := uuid.New()
	for _, tt := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, adjustPath, stockAdjustment(id, "adjustment_in", "1", "count_error")},
		{http.MethodPost, countPath, counted(id, "1", nil)},
		{http.MethodGet, countPath, nil},
		{http.MethodGet, "/inventory/negative-stock", nil},
		{http.MethodGet, "/inventory/low-stock", nil},
		{http.MethodGet, "/inventory/stock-alerts", nil},
	} {
		env.cash(t, tt.method, tt.path, tt.body, cashier, http.StatusForbidden, nil)
	}
}
