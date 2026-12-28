package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// These tests need a migrated database and connect as the application role
// (kipu_app), so row-level security applies. They are skipped unless
// KIPU_TEST_DATABASE_URL is set. Most run in a transaction that is rolled
// back; the concurrency test must commit, so it leaves one test tenant behind.
const testDatabaseURLEnv = "KIPU_TEST_DATABASE_URL"

func appPool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv(testDatabaseURLEnv)
	if url == "" {
		t.Skipf("%s is not set; skipping database integration test", testDatabaseURLEnv)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// rolledBack returns a transaction that is rolled back when the test ends.
// database.WithTenant opens savepoints inside it.
func rolledBack(t *testing.T, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) })
	return tx
}

type fixture struct {
	tenantID   uuid.UUID
	userID     uuid.UUID
	locationID uuid.UUID
	products   []uuid.UUID
}

// seed creates a tenant with a location, an owner, and one product per entry
// of productRules (nil follows the tenant's allow_negative_stock).
func seed(t *testing.T, db database.Beginner, tenantAllowsNegative bool, productRules ...*bool) fixture {
	t.Helper()

	ctx := t.Context()
	f := fixture{tenantID: uuid.New()}
	err := database.WithTenant(ctx, db, f.tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, f.tenantID); err != nil {
			return fmt.Errorf("create tenant: %w", err)
		}
		if _, err := tx.Exec(ctx, "UPDATE tenants SET allow_negative_stock = $1 WHERE id = $2",
			tenantAllowsNegative, f.tenantID); err != nil {
			return fmt.Errorf("set tenant rule: %w", err)
		}
		location, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: f.tenantID, Name: "Main"})
		if err != nil {
			return fmt.Errorf("create location: %w", err)
		}
		f.locationID = location.ID
		user, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: f.tenantID, FullName: "Test Owner", Role: "owner", PasswordHash: "not-a-real-hash",
		})
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
		f.userID = user.ID
		for i, rule := range productRules {
			product, err := q.CreateProduct(ctx, store.CreateProductParams{
				TenantID:           f.tenantID,
				Name:               fmt.Sprintf("Product %d", i),
				BaseUnit:           "unit",
				MinStock:           pgtype.Numeric{Int: big.NewInt(0), Valid: true},
				AllowNegativeStock: rule,
			})
			if err != nil {
				return fmt.Errorf("create product: %w", err)
			}
			f.products = append(f.products, product.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return f
}

func (f fixture) ctx(t *testing.T) context.Context {
	return auth.WithPrincipal(t.Context(), auth.Principal{TenantID: f.tenantID, UserID: f.userID, Role: "owner"})
}

func (f fixture) apply(t *testing.T, db database.Beginner, movements ...inventory.Movement) ([]store.InventoryMovement, error) {
	t.Helper()
	return f.applyWithSource(t, db, inventory.Source{Type: inventory.SourceAdjustment}, movements...)
}

func (f fixture) applyWithSource(t *testing.T, db database.Beginner, source inventory.Source, movements ...inventory.Movement) ([]store.InventoryMovement, error) {
	t.Helper()

	ctx := f.ctx(t)
	var rows []store.InventoryMovement
	err := database.WithTenant(ctx, db, f.tenantID, func(tx pgx.Tx) error {
		var err error
		rows, err = inventory.ApplyMovements(ctx, tx, source, movements)
		return err
	})
	return rows, err
}

func (f fixture) movement(product int, batchID *uuid.UUID, typ inventory.MovementType, qtyMilli int64) inventory.Movement {
	var reason *string
	if typ == inventory.MovementAdjustmentIn || typ == inventory.MovementAdjustmentOut || typ == inventory.MovementWriteoff {
		r := "test adjustment"
		reason = &r
	}
	var unitCost *int64
	if typ == inventory.MovementInitialStock || typ == inventory.MovementPurchaseIn || typ == inventory.MovementReturnIn {
		unitCost = ptr[int64](1_250_500_000)
	}
	return inventory.Movement{
		LocationID:     f.locationID,
		ProductID:      f.products[product],
		BatchID:        batchID,
		Type:           typ,
		QtyMilli:       qtyMilli,
		UnitCostMicros: unitCost,
		Reason:         reason,
	}
}

// balance returns the stock balance of one key in thousandths and fails the
// test unless it equals the sum of that key's movements. ok is false when the
// balance row does not exist.
func (f fixture) balance(t *testing.T, db database.Beginner, product int, batchID *uuid.UUID) (qtyMilli int64, ok bool) {
	t.Helper()

	var sum int64
	err := database.WithTenant(t.Context(), db, f.tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(t.Context(), `
SELECT (quantity * 1000)::bigint FROM stock_balances
WHERE tenant_id = $1 AND location_id = $2 AND product_id = $3 AND batch_id IS NOT DISTINCT FROM $4`,
			f.tenantID, f.locationID, f.products[product], batchID).Scan(&qtyMilli)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ok = true
		return tx.QueryRow(t.Context(), `
SELECT (COALESCE(sum(quantity_delta), 0) * 1000)::bigint FROM inventory_movements
WHERE tenant_id = $1 AND location_id = $2 AND product_id = $3 AND batch_id IS NOT DISTINCT FROM $4`,
			f.tenantID, f.locationID, f.products[product], batchID).Scan(&sum)
	})
	if err != nil {
		t.Fatalf("read balance: %v", err)
	}
	if ok && sum != qtyMilli {
		t.Fatalf("product %d batch %v: SUM(quantity_delta) = %d, stock_balances.quantity = %d", product, batchID, sum, qtyMilli)
	}
	return qtyMilli, ok
}

func (f fixture) requireBalance(t *testing.T, db database.Beginner, product int, batchID *uuid.UUID, want int64) {
	t.Helper()

	got, ok := f.balance(t, db, product, batchID)
	if !ok {
		t.Fatalf("product %d batch %v: no stock balance", product, batchID)
	}
	if got != want {
		t.Fatalf("product %d batch %v: quantity = %d, want %d", product, batchID, got, want)
	}
}

func ptr[T any](v T) *T { return &v }

func TestApplyMovementsRecordsKardexAndBalances(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil, nil)
	f.trackLots(t, tx, 2)
	lot := ptr(f.lot(t, tx, 2, "L1", 30))

	// Product 2 comes first so the input order differs from the lock order.
	input := []inventory.Movement{
		f.movement(2, lot, inventory.MovementPurchaseIn, 3000),
		f.movement(0, nil, inventory.MovementInitialStock, 10000),
		f.movement(0, nil, inventory.MovementSaleOut, -2500),
		f.movement(1, nil, inventory.MovementAdjustmentIn, 1250),
	}
	rows, err := f.apply(t, tx, input...)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	if len(rows) != len(input) {
		t.Fatalf("got %d rows, want %d", len(rows), len(input))
	}
	for i, row := range rows {
		m := input[i]
		if row.ProductID != m.ProductID || row.MovementType != string(m.Type) || row.CreatedBy != f.userID ||
			(row.BatchID == nil) != (m.BatchID == nil) {
			t.Fatalf("row %d = %+v, want movement %+v by %s", i, row, m, f.userID)
		}
	}

	f.requireBalance(t, tx, 0, nil, 7500)
	f.requireBalance(t, tx, 2, lot, 3000)
	f.requireBalance(t, tx, 1, nil, 1250)

	// A later call adds to the same balances.
	if _, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementWriteoff, -500)); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	f.requireBalance(t, tx, 0, nil, 7000)
}

func TestApplyMovementsNegativeStockRule(t *testing.T) {
	pool := appPool(t, 0)

	tests := []struct {
		name        string
		tenant      bool
		product     *bool
		wantAllowed bool
	}{
		{"tenant allows by default", true, nil, true},
		{"tenant forbids", false, nil, false},
		{"product allows over tenant", false, ptr(true), true},
		{"product forbids over tenant", true, ptr(false), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := rolledBack(t, pool)
			f := seed(t, tx, tt.tenant, tt.product)
			if _, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementInitialStock, 2000)); err != nil {
				t.Fatalf("seed stock: %v", err)
			}

			// The first sale fits; the second takes the balance below zero.
			_, err := f.apply(t, tx,
				f.movement(0, nil, inventory.MovementSaleOut, -1500),
				f.movement(0, nil, inventory.MovementSaleOut, -1000),
			)

			if tt.wantAllowed {
				if err != nil {
					t.Fatalf("apply: %v", err)
				}
				f.requireBalance(t, tx, 0, nil, -500)
				return
			}

			var insufficient *inventory.InsufficientStockError
			if !errors.As(err, &insufficient) || !errors.Is(err, inventory.ErrInsufficientStock) {
				t.Fatalf("err = %v, want *InsufficientStockError", err)
			}
			if insufficient.ProductID != f.products[0] || insufficient.LocationID != f.locationID ||
				insufficient.AvailableMilli != 500 || insufficient.RequestedMilli != 1000 {
				t.Fatalf("error = %+v, want 500 available and 1000 requested", insufficient)
			}
			// The failed call left nothing behind, not even the first sale.
			f.requireBalance(t, tx, 0, nil, 2000)
		})
	}
}

func TestApplyMovementsAllowsInboundOntoNegativeBalance(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)

	if _, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementSaleOut, -5000)); err != nil {
		t.Fatalf("sale: %v", err)
	}
	// The tenant later forbids negative stock: entries still fit, sales do not.
	if _, err := tx.Exec(t.Context(), "UPDATE tenants SET allow_negative_stock = false WHERE id = $1", f.tenantID); err != nil {
		t.Fatalf("forbid negative stock: %v", err)
	}
	if _, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementPurchaseIn, 2000)); err != nil {
		t.Fatalf("purchase onto negative balance: %v", err)
	}
	f.requireBalance(t, tx, 0, nil, -3000)

	if _, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementSaleOut, -1)); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("sale from negative balance: err = %v, want ErrInsufficientStock", err)
	}
}

func TestApplyMovementsRejectsAnotherTenantsProduct(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	victim := seed(t, tx, true, nil)
	attacker := seed(t, tx, true, nil)

	m := attacker.movement(0, nil, inventory.MovementInitialStock, 1000)
	m.ProductID = victim.products[0]
	if _, err := attacker.apply(t, tx, m); !errors.Is(err, inventory.ErrProductNotFound) {
		t.Fatalf("err = %v, want ErrProductNotFound", err)
	}
	if _, ok := victim.balance(t, tx, 0, nil); ok {
		t.Fatal("victim got a stock balance")
	}
}

// TestConcurrentApplyMovementsDoNotDeadlock runs 20 goroutines that each
// remove stock from the same balances, listed in a different random order on
// every call. Without the lock ordering in ApplyMovements, PostgreSQL detects
// deadlocks (40P01) and some calls fail.
func TestConcurrentApplyMovementsDoNotDeadlock(t *testing.T) {
	const (
		workers   = 20
		rounds    = 10
		saleMilli = 1500
		products  = 4
	)
	pool := appPool(t, workers+2)
	f := seed(t, pool, true, nil, nil, nil, nil, nil, nil)
	f.trackLots(t, pool, products)
	lot := ptr(f.lot(t, pool, products, "L1", 30))

	// Products 0-3 and the lot of product 4 start with stock. Product 5 has no
	// balance yet, so the workers also race to create it.
	initial := []inventory.Movement{f.movement(products, lot, inventory.MovementPurchaseIn, 1_000_000)}
	for p := range products {
		initial = append(initial, f.movement(p, nil, inventory.MovementInitialStock, 1_000_000))
	}
	if _, err := f.apply(t, pool, initial...); err != nil {
		t.Fatalf("seed stock: %v", err)
	}

	start := make(chan struct{})
	errs := make(chan error, workers*rounds)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewPCG(uint64(w), 7)) //nolint:gosec // G404: test shuffling, not security.
			<-start
			for range rounds {
				sale := []inventory.Movement{
					f.movement(products, lot, inventory.MovementSaleOut, -saleMilli),
					f.movement(products+1, nil, inventory.MovementSaleOut, -saleMilli),
				}
				for p := range products {
					sale = append(sale, f.movement(p, nil, inventory.MovementSaleOut, -saleMilli))
				}
				rng.Shuffle(len(sale), func(i, j int) { sale[i], sale[j] = sale[j], sale[i] })
				if _, err := f.apply(t, pool, sale...); err != nil {
					errs <- err
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("apply: %v", err)
	}
	sold := int64(workers * rounds * saleMilli)
	for p := range products {
		f.requireBalance(t, pool, p, nil, 1_000_000-sold)
	}
	f.requireBalance(t, pool, products, lot, 1_000_000-sold)
	f.requireBalance(t, pool, products+1, nil, -sold)
}

func (f fixture) balanceWithAvgCost(t *testing.T, db database.Beginner, product int, batchID *uuid.UUID) (qtyMilli, avgCostMicros int64, ok bool) {
	t.Helper()

	err := database.WithTenant(t.Context(), db, f.tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(t.Context(), `
SELECT (quantity * 1000)::bigint, (avg_cost * 1000000)::bigint FROM stock_balances
WHERE tenant_id = $1 AND location_id = $2 AND product_id = $3 AND batch_id IS NOT DISTINCT FROM $4`,
			f.tenantID, f.locationID, f.products[product], batchID).Scan(&qtyMilli, &avgCostMicros)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ok = true
		return nil
	})
	if err != nil {
		t.Fatalf("read balanceWithAvgCost: %v", err)
	}
	return qtyMilli, avgCostMicros, ok
}

func TestApplyInitialStockWeightedAvgCostAndZeroQtyCost(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)

	// Product 0 receives two opening stock rows:
	//   3 units @ $100.00 + 1 unit @ $200.00 => 4 units @ $125.00
	// Product 1 receives zero stock with an opening cost basis of $1,500.50.
	items := []inventory.InitialStockItem{
		{
			LocationID:     f.locationID,
			ProductID:      f.products[0],
			QtyMilli:       3_000,
			UnitCostMicros: 100_000_000,
		},
		{
			LocationID:     f.locationID,
			ProductID:      f.products[0],
			QtyMilli:       1_000,
			UnitCostMicros: 200_000_000,
		},
		{
			LocationID:     f.locationID,
			ProductID:      f.products[1],
			QtyMilli:       0,
			UnitCostMicros: 1_500_500_000,
		},
	}

	ctx := f.ctx(t)
	err := database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, inner, inventory.Source{Type: inventory.SourceCatalogImport}, items)
	})
	if err != nil {
		t.Fatalf("ApplyInitialStock: %v", err)
	}

	// Product 0: balance matches SUM(movements), weighted avg_cost = $125.
	f.requireBalance(t, tx, 0, nil, 4_000)
	qty0, avg0, ok0 := f.balanceWithAvgCost(t, tx, 0, nil)
	if !ok0 || qty0 != 4_000 || avg0 != 125_000_000 {
		t.Fatalf("product 0 = (%d, %d, %v), want (4000, 125000000, true)", qty0, avg0, ok0)
	}

	// Verify movements are initial_stock authored by f.userID.
	var movCount int
	var createdBy uuid.UUID
	err = database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		return inner.QueryRow(ctx, `
SELECT count(*), min(created_by::text)::uuid FROM inventory_movements
WHERE tenant_id = $1 AND product_id = $2 AND movement_type = 'initial_stock'`,
			f.tenantID, f.products[0]).Scan(&movCount, &createdBy)
	})
	if err != nil {
		t.Fatalf("check movements: %v", err)
	}
	if movCount != 2 || createdBy != f.userID {
		t.Fatalf("movements = (%d, %s), want (2, %s)", movCount, createdBy, f.userID)
	}

	// Product 1: zero quantity balance with avg_cost set, and zero movements.
	qty1, avg1, ok1 := f.balanceWithAvgCost(t, tx, 1, nil)
	if !ok1 || qty1 != 0 || avg1 != 1_500_500_000 {
		t.Fatalf("product 1 = (%d, %d, %v), want (0, 1500500000, true)", qty1, avg1, ok1)
	}
	var movCount1 int
	err = database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		return inner.QueryRow(ctx, `
SELECT count(*) FROM inventory_movements
WHERE tenant_id = $1 AND product_id = $2`,
			f.tenantID, f.products[1]).Scan(&movCount1)
	})
	if err != nil {
		t.Fatalf("check movements product 1: %v", err)
	}
	if movCount1 != 0 {
		t.Fatalf("product 1 movements = %d, want 0", movCount1)
	}

	// Calling ApplyInitialStock again for product 0 must fail loudly (no ON CONFLICT).
	err = database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, inner, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{{
			LocationID:     f.locationID,
			ProductID:      f.products[0],
			QtyMilli:       1_000,
			UnitCostMicros: 100_000_000,
		}})
	})
	if err == nil {
		t.Fatal("second ApplyInitialStock succeeded, want unique violation error")
	}
}

func TestApplyInitialStockRejectsAnotherTenantsProduct(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	victim := seed(t, tx, true, nil)
	attacker := seed(t, tx, true, nil)

	ctx := attacker.ctx(t)
	err := database.WithTenant(ctx, tx, attacker.tenantID, func(inner pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, inner, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{{
			LocationID:     attacker.locationID,
			ProductID:      victim.products[0],
			QtyMilli:       1_000,
			UnitCostMicros: 50_000_000,
		}})
	})
	if err == nil {
		t.Fatal("cross-tenant ApplyInitialStock succeeded, want FK/RLS error")
	}
	if _, ok := victim.balance(t, tx, 0, nil); ok {
		t.Fatal("victim got a stock balance")
	}
}

func (f fixture) purchase(product int, batchID *uuid.UUID, qtyMilli, unitCostMicros int64) inventory.Movement {
	return inventory.Movement{
		LocationID:     f.locationID,
		ProductID:      f.products[product],
		BatchID:        batchID,
		Type:           inventory.MovementPurchaseIn,
		QtyMilli:       qtyMilli,
		UnitCostMicros: &unitCostMicros,
	}
}

func (f fixture) requireBalanceAndAvgCost(t *testing.T, db database.Beginner, product int, batchID *uuid.UUID, wantQty, wantAvg int64) {
	t.Helper()

	f.requireBalance(t, db, product, batchID, wantQty)
	qty, avg, ok := f.balanceWithAvgCost(t, db, product, batchID)
	if !ok || qty != wantQty || avg != wantAvg {
		t.Fatalf("product %d batch %v = (qty=%d, avg=%d, ok=%v), want (%d, %d, true)",
			product, batchID, qty, avg, ok, wantQty, wantAvg)
	}
}

func TestApplyMovementsMovingWeightedAverageCost(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil, nil, nil, nil)
	f.trackLots(t, tx, 4)
	lot := ptr(f.lot(t, tx, 4, "L1", 30))
	otherLot := ptr(f.lot(t, tx, 4, "L2", 60))

	// Product 0: zero -> 10 @ $100 -> +5 @ $130 => 15 @ $110.
	// Sales, writeoffs, and an adjustment_in without a cost leave avg_cost unchanged.
	if _, err := f.apply(t, tx,
		f.purchase(0, nil, 10_000, 100*inventory.CostScale),
		f.purchase(0, nil, 5_000, 130*inventory.CostScale),
	); err != nil {
		t.Fatalf("product 0 purchases: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, nil, 15_000, 110*inventory.CostScale)

	if _, err := f.apply(t, tx,
		f.movement(0, nil, inventory.MovementSaleOut, -3_000),
		f.movement(0, nil, inventory.MovementAdjustmentIn, 3_000),
		f.movement(0, nil, inventory.MovementWriteoff, -1_000),
	); err != nil {
		t.Fatalf("non-purchase movements: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, nil, 14_000, 110*inventory.CostScale)

	// Each lot of Product 4 tracks its own independent average cost.
	if _, err := f.apply(t, tx,
		f.purchase(4, lot, 4_000, 250*inventory.CostScale),
		f.purchase(4, otherLot, 1_000, 90*inventory.CostScale),
	); err != nil {
		t.Fatalf("product 4 lot purchases: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 4, lot, 4_000, 250*inventory.CostScale)
	f.requireBalanceAndAvgCost(t, tx, 4, otherLot, 1_000, 90*inventory.CostScale)

	// Product 1: negative stock (-5) -> buy 2 @ $200 => -3 @ $200 -> buy 10 @ $300 => 7 @ $300.
	if _, err := f.apply(t, tx, f.movement(1, nil, inventory.MovementSaleOut, -5_000)); err != nil {
		t.Fatalf("product 1 negative sale: %v", err)
	}
	if _, err := f.apply(t, tx, f.purchase(1, nil, 2_000, 200*inventory.CostScale)); err != nil {
		t.Fatalf("product 1 first purchase on negative: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 1, nil, -3_000, 200*inventory.CostScale)

	if _, err := f.apply(t, tx, f.purchase(1, nil, 10_000, 300*inventory.CostScale)); err != nil {
		t.Fatalf("product 1 second purchase on negative: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 1, nil, 7_000, 300*inventory.CostScale)

	// Product 2 vs Product 3: mixed order in one call.
	// Start both at 10 @ $100.
	if _, err := f.apply(t, tx,
		f.purchase(2, nil, 10_000, 100*inventory.CostScale),
		f.purchase(3, nil, 10_000, 100*inventory.CostScale),
	); err != nil {
		t.Fatalf("seed products 2 & 3: %v", err)
	}
	// Product 2: sell 10 (hits 0), then buy 5 @ $200 => 5 @ $200.
	// Product 3: buy 5 @ $200 (15 @ $133.333333), then sell 10 => 5 @ $133.333333.
	if _, err := f.apply(t, tx,
		f.movement(2, nil, inventory.MovementSaleOut, -10_000),
		f.purchase(2, nil, 5_000, 200*inventory.CostScale),
		f.purchase(3, nil, 5_000, 200*inventory.CostScale),
		f.movement(3, nil, inventory.MovementSaleOut, -10_000),
	); err != nil {
		t.Fatalf("mixed movements: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 2, nil, 5_000, 200*inventory.CostScale)
	f.requireBalanceAndAvgCost(t, tx, 3, nil, 5_000, 133_333_333)
}

func TestApplyMovementsPurchaseRollbackPreservesAvgCost(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, false, nil, nil)

	// Pick the product with the smaller UUID so ApplyMovements commits its
	// UpdateStockBalance before hitting the failing sale on the second product.
	first, second := 0, 1
	if f.products[0].String() > f.products[1].String() {
		first, second = 1, 0
	}

	if _, err := f.apply(t, tx, f.purchase(first, nil, 5_000, 100*inventory.CostScale)); err != nil {
		t.Fatalf("initial purchase: %v", err)
	}
	_, err := f.apply(t, tx,
		f.purchase(first, nil, 5_000, 500*inventory.CostScale),
		f.movement(second, nil, inventory.MovementSaleOut, -1_000),
	)
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("err = %v, want ErrInsufficientStock", err)
	}
	f.requireBalanceAndAvgCost(t, tx, first, nil, 5_000, 100*inventory.CostScale)
}

func TestConcurrentPurchasesMaintainAccurateMovingAverageCost(t *testing.T) {
	const workers = 12
	pool := appPool(t, workers+2)
	f := seed(t, pool, true, nil)

	// Each worker purchases 2 units at widely spaced costs ($100, $200, ..., $1,200)
	// against a balance that does not exist yet.
	const qtyPerWorker = 2_000
	var totalQty int64
	totalValue := new(big.Int)
	for w := range workers {
		cost := int64(w+1) * 100 * inventory.CostScale
		totalQty += qtyPerWorker
		totalValue.Add(totalValue, new(big.Int).Mul(big.NewInt(qtyPerWorker), big.NewInt(cost)))
	}
	exactWeightedAvg := new(big.Int).Quo(totalValue, big.NewInt(totalQty)).Int64()

	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		cost := int64(w+1) * 100 * inventory.CostScale
		go func() {
			defer wg.Done()
			<-start
			if _, err := f.apply(t, pool, f.purchase(0, nil, qtyPerWorker, cost)); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent purchase: %v", err)
	}

	f.requireBalance(t, pool, 0, nil, totalQty)
	_, gotAvg, ok := f.balanceWithAvgCost(t, pool, 0, nil)
	if !ok {
		t.Fatal("missing stock balance after concurrent purchases")
	}
	diff := gotAvg - exactWeightedAvg
	if diff < 0 {
		diff = -diff
	}
	if diff > workers/2 {
		t.Fatalf("avg_cost = %d, want within %d micros of exact weighted avg %d (diff=%d)",
			gotAvg, workers/2, exactWeightedAvg, diff)
	}
}

func TestKardexSeqAndResultingBalances(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, false, nil)
	ctx := f.ctx(t)

	// 1. Initial stock: 2 items for product 0 (3 @ 100, 1 @ 200 -> qty 4, avg 125).
	if err := database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, inner, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{
			{LocationID: f.locationID, ProductID: f.products[0], QtyMilli: 3_000, UnitCostMicros: 100_000_000},
			{LocationID: f.locationID, ProductID: f.products[0], QtyMilli: 1_000, UnitCostMicros: 200_000_000},
		})
	}); err != nil {
		t.Fatalf("ApplyInitialStock: %v", err)
	}

	// 2. Two purchase lines for the same product in one call, plus an adjustment with trimmed reason.
	purchaseID := uuid.New()
	if _, err := f.applyWithSource(t, tx, inventory.Source{Type: inventory.SourcePurchase, ID: &purchaseID},
		f.purchase(0, nil, 4_000, 225_000_000), // qty 8, avg (4*125 + 4*225)/8 = 175
		f.purchase(0, nil, 2_000, 325_000_000), // qty 10, avg (8*175 + 2*325)/10 = 205
	); err != nil {
		t.Fatalf("purchase apply: %v", err)
	}

	reason := "  damaged box  "
	adj := f.movement(0, nil, inventory.MovementAdjustmentOut, -2_000)
	adj.Reason = &reason
	if _, err := f.applyWithSource(t, tx, inventory.Source{Type: inventory.SourceAdjustment}, adj); err != nil {
		t.Fatalf("adjustment apply: %v", err)
	}

	var rows []store.ListProductMovementsRow
	if err := database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		var err error
		rows, err = store.New(inner).ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID: f.tenantID, ProductID: f.products[0], RowLimit: 10, RowOffset: 0,
		})
		return err
	}); err != nil {
		t.Fatalf("ListProductMovements: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("got %d movements, want 5", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if rows[i-1].Seq <= rows[i].Seq {
			t.Fatalf("seq not strictly descending: rows[%d].Seq=%d <= rows[%d].Seq=%d", i-1, rows[i-1].Seq, i, rows[i].Seq)
		}
	}
	if rows[0].Reason == nil || *rows[0].Reason != "damaged box" {
		t.Fatalf("trimmed reason = %v, want %q", rows[0].Reason, "damaged box")
	}

	// Latest movement's balance_after and avg_cost_after must match stock_balances.
	qty, avg, ok := f.balanceWithAvgCost(t, tx, 0, nil)
	if !ok || qty != 8_000 || avg != 205_000_000 {
		t.Fatalf("stock_balances = (%d, %d, %v), want (8000, 205000000, true)", qty, avg, ok)
	}
	var topBal, topAvg int64
	if err := database.WithTenant(ctx, tx, f.tenantID, func(inner pgx.Tx) error {
		return inner.QueryRow(ctx, `
SELECT (balance_after * 1000)::bigint, (avg_cost_after * 1000000)::bigint
FROM inventory_movements
WHERE tenant_id = $1 AND id = $2`, f.tenantID, rows[0].ID).Scan(&topBal, &topAvg)
	}); err != nil {
		t.Fatalf("read top movement: %v", err)
	}
	if topBal != qty || topAvg != avg {
		t.Fatalf("latest movement (%d, %d) != stock_balances (%d, %d)", topBal, topAvg, qty, avg)
	}
}

// TestConcurrentPurchasesOrderBySeqMatchesFinalBalance proves that ordering by
// seq DESC puts the true final balance on top even when an earlier transaction
// (earlier created_at) waits on the balance lock and applies second.
func TestConcurrentPurchasesOrderBySeqMatchesFinalBalance(t *testing.T) {
	pool := appPool(t, 4)
	f := seed(t, pool, false, nil)
	ctx := f.ctx(t)

	// Seed initial balance so both transactions contend on the existing row.
	p0 := uuid.New()
	if _, err := f.applyWithSource(t, pool, inventory.Source{Type: inventory.SourcePurchase, ID: &p0},
		f.purchase(0, nil, 10_000, 100_000_000)); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}

	// Start txA first so its transaction timestamp (created_at) is earlier.
	txA, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin txA: %v", err)
	}
	defer func() { _ = txA.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := txA.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("txA warmup: %v", err)
	}
	time.Sleep(25 * time.Millisecond)

	// Start txB later, lock the balance, and apply its purchase first.
	txB, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin txB: %v", err)
	}
	defer func() { _ = txB.Rollback(context.WithoutCancel(ctx)) }()
	pB := uuid.New()
	if _, err := f.applyWithSource(t, txB, inventory.Source{Type: inventory.SourcePurchase, ID: &pB},
		f.purchase(0, nil, 10_000, 200_000_000)); err != nil {
		t.Fatalf("txB purchase: %v", err)
	}

	// Now txA tries to apply while txB still holds the lock, so txA blocks.
	doneA := make(chan error, 1)
	go func() {
		pA := uuid.New()
		_, err := f.applyWithSource(t, txA, inventory.Source{Type: inventory.SourcePurchase, ID: &pA},
			f.purchase(0, nil, 10_000, 300_000_000))
		if err != nil {
			doneA <- err
			return
		}
		doneA <- txA.Commit(ctx)
	}()

	select {
	case err := <-doneA:
		t.Fatalf("txA did not wait for txB's lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	if err := txB.Commit(ctx); err != nil {
		t.Fatalf("commit txB: %v", err)
	}
	if err := <-doneA; err != nil {
		t.Fatalf("txA failed: %v", err)
	}

	// Top movement by seq DESC must match stock_balances (30 units, avg 200).
	qty, avg, ok := f.balanceWithAvgCost(t, pool, 0, nil)
	if !ok || qty != 30_000 || avg != 200_000_000 {
		t.Fatalf("stock_balances = (%d, %d, %v), want (30000, 200000000, true)", qty, avg, ok)
	}
	var topRows []store.ListProductMovementsRow
	if err := database.WithTenant(ctx, pool, f.tenantID, func(inner pgx.Tx) error {
		var err error
		topRows, err = store.New(inner).ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID: f.tenantID, ProductID: f.products[0], RowLimit: 2, RowOffset: 0,
		})
		return err
	}); err != nil {
		t.Fatalf("ListProductMovements: %v", err)
	}
	if len(topRows) != 2 {
		t.Fatalf("got %d rows, want 2", len(topRows))
	}
	if !topRows[0].CreatedAt.Before(topRows[1].CreatedAt) {
		t.Fatalf("expected txA created_at (%s) to be strictly before txB (%s)", topRows[0].CreatedAt, topRows[1].CreatedAt)
	}
	var topBal, topAvg int64
	if err := database.WithTenant(ctx, pool, f.tenantID, func(inner pgx.Tx) error {
		return inner.QueryRow(ctx, `
SELECT (balance_after * 1000)::bigint, (avg_cost_after * 1000000)::bigint
FROM inventory_movements
WHERE tenant_id = $1 AND id = $2`, f.tenantID, topRows[0].ID).Scan(&topBal, &topAvg)
	}); err != nil {
		t.Fatalf("read top movement: %v", err)
	}
	if topBal != qty || topAvg != avg {
		t.Fatalf("top movement by seq (%d, %d) != stock_balances (%d, %d)", topBal, topAvg, qty, avg)
	}
}
