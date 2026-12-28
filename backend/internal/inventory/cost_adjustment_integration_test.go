package inventory_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// requireCostChain checks that every movement of the tenant starts at the average
// cost where the one before it ended, that movements without their own cost use
// it, and that the last one matches the balance.
func (f fixture) requireCostChain(t *testing.T, db database.Beginner) {
	t.Helper()
	var broken int
	f.must(t, db, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
WITH chain AS (
    SELECT m.*,
           lag(avg_cost_after) OVER w AS prev_avg,
           lag(balance_after) OVER w AS prev_balance,
           lead(seq) OVER w IS NULL AS is_last
    FROM inventory_movements AS m
    WHERE tenant_id = $1
    WINDOW w AS (PARTITION BY location_id, product_id, batch_id ORDER BY seq)
)
SELECT count(*) FROM chain AS c
JOIN stock_balances AS sb
    ON sb.tenant_id = c.tenant_id AND sb.location_id = c.location_id AND sb.product_id = c.product_id
   AND sb.batch_id IS NOT DISTINCT FROM c.batch_id
WHERE c.avg_cost_before IS NULL
   OR c.avg_cost_before <> COALESCE(c.prev_avg, c.avg_cost_before)
   OR c.balance_after <> COALESCE(c.prev_balance, 0) + c.quantity_delta
   OR (c.movement_type IN ('sale_out', 'adjustment_out', 'writeoff')
       AND (c.unit_cost <> c.avg_cost_before OR c.avg_cost_after <> c.avg_cost_before))
   OR (c.is_last AND (c.avg_cost_after <> sb.avg_cost OR c.balance_after <> sb.quantity))`,
			f.tenantID).Scan(&broken)
	})
	if broken != 0 {
		t.Fatalf("%d movements break the cost chain", broken)
	}
}

func (f fixture) adjustCost(t *testing.T, db database.Beginner, product int, batchID *uuid.UUID, expected, next int64) (inventory.CostAdjustmentResult, error) {
	t.Helper()
	return inventory.AdjustCost(f.ctx(t), db, inventory.CostAdjustmentInput{
		ProductID: f.products[product], LocationID: &f.locationID, BatchID: batchID,
		ExpectedAvgCostMicros: expected, NewUnitCostMicros: next, Reason: " mistyped cost ",
	})
}

func TestInboundCostsAverageIn(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)
	if _, err := f.apply(t, tx, f.purchase(0, nil, 10_000, 100*cost)); err != nil {
		t.Fatal(err)
	}

	// A return comes back at what it cost when it was sold.
	returned := f.movement(0, nil, inventory.MovementReturnIn, 10_000)
	returned.UnitCostMicros = ptr[int64](40 * cost)
	if _, err := f.apply(t, tx, returned); err != nil {
		t.Fatal(err)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, nil, 20_000, 70*cost)

	rows, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementAdjustmentIn, 5_000))
	if err != nil {
		t.Fatal(err)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, nil, 25_000, 70*cost)
	if got, _ := rows[0].UnitCost.Int64Value(); got.Int64 != 70 {
		t.Fatalf("adjustment_in without a cost: unit_cost = %v, want the average of 70", rows[0].UnitCost)
	}

	found := f.movement(0, nil, inventory.MovementAdjustmentIn, 25_000)
	found.UnitCostMicros = ptr[int64](30 * cost)
	// Outbound lines report the average at their turn, after the inbound one.
	rows, err = f.apply(t, tx, found, f.movement(0, nil, inventory.MovementWriteoff, -1_000))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := rows[1].UnitCost.Int64Value(); got.Int64 != 50 {
		t.Fatalf("writeoff unit_cost = %v, want 50", rows[1].UnitCost)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, nil, 49_000, 50*cost)

	f.must(t, tx, func(ctx context.Context, tx pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, tx, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{
			{LocationID: f.locationID, ProductID: f.products[1], QtyMilli: 1_000, UnitCostMicros: 100 * cost},
			{LocationID: f.locationID, ProductID: f.products[1], QtyMilli: 1_000, UnitCostMicros: 200 * cost},
		})
	})
	f.requireCostChain(t, tx)
	page, err := inventory.ListProductMovements(f.ctx(t), tx, f.tenantID, f.products[1], inventory.KardexFilter{IncludeCosts: true})
	if err != nil || *page.Items[1].Cost.AvgCostBefore != "0.000000" || *page.Items[0].Cost.AvgCostBefore != "100.000000" {
		t.Fatalf("initial stock kardex = %+v, %v", page.Items, err)
	}
}

func TestAdjustCost(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)
	if _, err := f.apply(t, tx, f.purchase(0, nil, 1_500, 100*cost)); err != nil {
		t.Fatal(err)
	}

	got, err := f.adjustCost(t, tx, 0, nil, 100*cost, 90_003_333)
	// 1.5 * -9.996667 = -14.9950005 pesos.
	if err != nil || got.ValueDeltaCents != -1_500 || got.QtyMilli != 1_500 ||
		got.AvgCostBeforeMicros != 100*cost || got.AvgCostAfterMicros != 90_003_333 {
		t.Fatalf("AdjustCost() = %+v, %v", got, err)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, nil, 1_500, 90_003_333)

	typ := inventory.MovementCostAdjustment
	page, err := inventory.ListProductMovements(f.ctx(t), tx, f.tenantID, f.products[0], inventory.KardexFilter{MovementType: &typ, IncludeCosts: true})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("kardex = %+v, %v; want the adjustment", page, err)
	}
	m := page.Items[0]
	if m.ID != got.MovementID || m.QuantityDelta != "0.000" || m.BalanceAfter != "1.500" || *m.Reason != "mistyped cost" ||
		m.Source.Type != inventory.SourceAdjustment || m.Source.ID != nil ||
		m.Cost.UnitCost != "90.003333" || *m.Cost.AvgCostBefore != "100.000000" || *m.Cost.AvgCostAfter != "90.003333" {
		t.Fatalf("kardex row = %+v, cost %+v", m, m.Cost)
	}

	// Repeating the request changes nothing and says what the cost is now.
	var changed *inventory.CostChangedError
	_, err = f.adjustCost(t, tx, 0, nil, 100*cost, 90_003_333)
	if !errors.Is(err, inventory.ErrCostChanged) || !errors.As(err, &changed) || changed.CurrentAvgCostMicros != 90_003_333 {
		t.Fatalf("stale cost: error = %v, want ErrCostChanged with the current one", err)
	}
	var invalid *inventory.ValidationError
	if _, err := f.adjustCost(t, tx, 0, nil, 90_003_333, 90_003_333); !errors.As(err, &invalid) || invalid.Field != "new_unit_cost" {
		t.Fatalf("same cost: error = %v, want ValidationError on new_unit_cost", err)
	}
	if _, err := f.adjustCost(t, tx, 1, nil, 0, cost); !errors.Is(err, inventory.ErrBalanceNotFound) {
		t.Fatalf("never stocked: error = %v, want ErrBalanceNotFound", err)
	}
	if _, ok := f.balance(t, tx, 1, nil); ok {
		t.Fatal("AdjustCost created a balance")
	}

	// Sold out and below zero: later sales still use the corrected cost.
	for _, sale := range []int64{1_500, 1_000} {
		if _, err := f.sell(t, tx, f.line(0, sale)); err != nil {
			t.Fatal(err)
		}
		_, avg, _ := f.balanceWithAvgCost(t, tx, 0, nil)
		got, err := f.adjustCost(t, tx, 0, nil, avg, avg+cost)
		if err != nil || got.ValueDeltaCents != 0 {
			t.Fatalf("without stock: AdjustCost() = %+v, %v; want no value change", got, err)
		}
	}
	sale, err := f.sell(t, tx, f.line(0, 1_000))
	if err != nil {
		t.Fatal(err)
	}
	requireSold(t, sale, sold{0, uuid.Nil, 1_000, 92_003_333})
	f.requireCostChain(t, tx)
}

func TestAdjustCostOfLots(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)
	f.trackLots(t, tx, 0)
	a := f.stockedLot(t, tx, 0, "A", 30, 2_000, 100*cost)
	expired := f.stockedLot(t, tx, 0, "OLD", -1, 2_000, 100*cost)
	if _, err := f.apply(t, tx, f.purchase(1, nil, 1_000, cost)); err != nil {
		t.Fatal(err)
	}

	if _, err := f.adjustCost(t, tx, 0, nil, 0, cost); !errors.Is(err, inventory.ErrBatchRequired) {
		t.Fatalf("without a lot: error = %v, want ErrBatchRequired", err)
	}
	if _, err := f.adjustCost(t, tx, 1, &a, cost, 2*cost); !errors.Is(err, inventory.ErrBatchNotAllowed) {
		t.Fatalf("lot of an untracked product: error = %v, want ErrBatchNotAllowed", err)
	}
	for _, lot := range []uuid.UUID{a, expired} {
		got, err := f.adjustCost(t, tx, 0, &lot, 100*cost, 80*cost)
		if err != nil || got.ValueDeltaCents != -4_000 || *got.BatchID != lot {
			t.Fatalf("AdjustCost() = %+v, %v", got, err)
		}
		f.requireBalanceAndAvgCost(t, tx, 0, &lot, 2_000, 80*cost)
	}
}

func TestAdjustCostChecksInputRoleAndLocation(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)
	if _, err := f.apply(t, tx, f.purchase(0, nil, 1_000, 100*cost)); err != nil {
		t.Fatal(err)
	}
	valid := inventory.CostAdjustmentInput{
		ProductID: f.products[0], ExpectedAvgCostMicros: 100 * cost, NewUnitCostMicros: 0, Reason: "gift",
	}
	as := func(role string) context.Context {
		return auth.WithPrincipal(t.Context(), auth.Principal{TenantID: f.tenantID, UserID: f.userID, Role: role})
	}

	for _, role := range []string{auth.RoleCashier, auth.RoleWarehouse, ""} {
		if _, err := inventory.AdjustCost(as(role), tx, valid); !errors.Is(err, inventory.ErrForbidden) {
			t.Errorf("role %q: error = %v, want ErrForbidden", role, err)
		}
	}
	if _, err := inventory.AdjustCost(t.Context(), tx, valid); !errors.Is(err, inventory.ErrNoPrincipal) {
		t.Errorf("no user: error = %v, want ErrNoPrincipal", err)
	}
	for field, mutate := range map[string]func(in *inventory.CostAdjustmentInput){
		"product_id":        func(in *inventory.CostAdjustmentInput) { in.ProductID = uuid.Nil },
		"location_id":       func(in *inventory.CostAdjustmentInput) { in.LocationID = &uuid.Nil },
		"batch_id":          func(in *inventory.CostAdjustmentInput) { in.BatchID = &uuid.Nil },
		"new_unit_cost":     func(in *inventory.CostAdjustmentInput) { in.NewUnitCostMicros = -1 },
		"expected_avg_cost": func(in *inventory.CostAdjustmentInput) { in.ExpectedAvgCostMicros = 1_000_000_000_000_000_000 },
		"reason":            func(in *inventory.CostAdjustmentInput) { in.Reason = strings.Repeat("a", 501) },
	} {
		in := valid
		mutate(&in)
		var invalid *inventory.ValidationError
		if _, err := inventory.AdjustCost(as(auth.RoleAdmin), tx, in); !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%s: error = %v, want a ValidationError on it", field, err)
		}
	}

	unknown := valid
	unknown.ProductID = uuid.New()
	if _, err := inventory.AdjustCost(as(auth.RoleAdmin), tx, unknown); !errors.Is(err, inventory.ErrProductNotFound) {
		t.Errorf("unknown product: error = %v, want ErrProductNotFound", err)
	}
	// The only location is the default, until there is a second one.
	if got, err := inventory.AdjustCost(as(auth.RoleAdmin), tx, valid); err != nil || got.LocationID != f.locationID {
		t.Fatalf("AdjustCost() = %+v, %v", got, err)
	}
	f.must(t, tx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := store.New(tx).CreateLocation(ctx, store.CreateLocationParams{TenantID: f.tenantID, Name: "Second"})
		return err
	})
	var invalid *inventory.ValidationError
	if _, err := inventory.AdjustCost(as(auth.RoleAdmin), tx, valid); !errors.As(err, &invalid) || invalid.Field != "location_id" {
		t.Errorf("two locations: error = %v, want a ValidationError on location_id", err)
	}
}
