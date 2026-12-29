package inventory_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const cost = inventory.CostScale

func (f fixture) do(t *testing.T, db database.Beginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	ctx := f.ctx(t)
	return database.WithTenant(ctx, db, f.tenantID, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

func (f fixture) must(t *testing.T, db database.Beginner, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	if err := f.do(t, db, fn); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) enableLotsModule(t *testing.T, db database.Beginner) {
	t.Helper()
	f.must(t, db, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE tenants SET enabled_modules = '["lots"]' WHERE id = $1`, f.tenantID)
		return err
	})
}

// trackLots turns lot tracking on for a product without stock.
func (f fixture) trackLots(t *testing.T, db database.Beginner, product int) {
	t.Helper()
	f.enableLotsModule(t, db)
	if _, err := f.configure(t, db, product, inventory.LotTrackingInput{RequiresLot: true}); err != nil {
		t.Fatalf("track lots: %v", err)
	}
}

func (f fixture) configure(t *testing.T, db database.Beginner, product int, in inventory.LotTrackingInput) (inventory.LotTrackingResult, error) {
	t.Helper()
	return inventory.ConfigureLotTracking(f.ctx(t), db, f.products[product], in)
}

// day returns the business day that is some days from today, by the database's
// clock.
func (f fixture) day(t *testing.T, db database.Beginner, days int) time.Time {
	t.Helper()
	var d time.Time
	f.must(t, db, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT business_date(now()) + $1::integer", days).Scan(&d)
	})
	return d
}

func (f fixture) getOrCreate(t *testing.T, db database.Beginner, product int, code string, expiresOn time.Time) (inventory.Batch, error) {
	t.Helper()
	var batch inventory.Batch
	err := f.do(t, db, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		batch, err = inventory.GetOrCreateBatch(ctx, tx, f.products[product], code, expiresOn)
		return err
	})
	return batch, err
}

// lot registers a lot that expires some days from today.
func (f fixture) lot(t *testing.T, db database.Beginner, product int, code string, days int) uuid.UUID {
	t.Helper()
	batch, err := f.getOrCreate(t, db, product, code, f.day(t, db, days))
	if err != nil {
		t.Fatalf("create lot: %v", err)
	}
	return batch.ID
}

// stockedLot registers a lot and buys qtyMilli of it.
func (f fixture) stockedLot(t *testing.T, db database.Beginner, product int, code string, days int, qtyMilli, unitCost int64) uuid.UUID {
	t.Helper()
	id := f.lot(t, db, product, code, days)
	if _, err := f.apply(t, db, f.purchase(product, &id, qtyMilli, unitCost)); err != nil {
		t.Fatalf("stock lot: %v", err)
	}
	return id
}

// writeOffAll empties a lot, expired or not, as DisposeBatch would.
func (f fixture) writeOffAll(t *testing.T, db database.Beginner, product int, batch uuid.UUID, qtyMilli int64) {
	t.Helper()
	const pin = "482159"
	f.must(t, db, func(ctx context.Context, tx pgx.Tx) error {
		return auth.AssignPIN(ctx, tx, f.tenantID, f.userID, auth.RoleOwner, pin)
	})
	approval, err := auth.ApproveByPIN(f.ctx(t), db, f.tenantID, f.userID, pin)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := inventory.DisposeBatch(f.ctx(t), db, approval, inventory.BatchDisposalInput{
		ID: uuid.New(), LocationID: f.locationID, BatchID: batch,
		Kind: inventory.DisposalWriteoff, QtyMilli: qtyMilli, Reason: "expired",
	}); err != nil {
		t.Fatalf("write off: %v", err)
	}
	f.requireBalance(t, db, product, &batch, 0)
}

// sell only takes the stock, so its transaction must be rolled back. Use
// checkout.sell to commit.
func (f fixture) sell(t *testing.T, db database.Beginner, lines ...inventory.SaleLine) ([]inventory.SaleAllocation, error) {
	t.Helper()
	var sold []inventory.SaleAllocation
	err := f.do(t, db, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		sold, err = inventory.SellStock(ctx, tx, uuid.New(), lines)
		return err
	})
	return sold, err
}

func (f fixture) line(product int, qtyMilli int64, picks ...inventory.BatchPick) inventory.SaleLine {
	return inventory.SaleLine{LocationID: f.locationID, ProductID: f.products[product], QtyMilli: qtyMilli, Picks: picks}
}

func requireConstraint(t *testing.T, err error, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != constraint {
		t.Fatalf("error = %v, want a violation of %s", err, constraint)
	}
}

type sold struct {
	line  int
	batch uuid.UUID
	qty   int64
	cost  int64
}

func requireSold(t *testing.T, got []inventory.SaleAllocation, want ...sold) {
	t.Helper()
	flat := make([]sold, len(got))
	for i, a := range got {
		flat[i] = sold{line: a.Line, qty: a.QtyMilli, cost: a.UnitCostMicros}
		if a.BatchID != nil {
			flat[i].batch = *a.BatchID
		}
		if a.MovementID == uuid.Nil {
			t.Errorf("allocation %d has no movement", i)
		}
	}
	if !slices.Equal(flat, want) {
		t.Fatalf("allocations = %+v, want %+v", flat, want)
	}
}

func TestGetOrCreateBatch(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)
	day := f.day(t, tx, 30)

	first, err := f.getOrCreate(t, tx, 0, " l-1 ", day)
	if err != nil || first.LotCode != "L-1" || !first.ExpiresOn.Equal(day) {
		t.Fatalf("created = %+v, %v", first, err)
	}
	if again, err := f.getOrCreate(t, tx, 0, "L-1", day.Add(5*time.Hour)); err != nil || again.ID != first.ID {
		t.Fatalf("same lot = %+v, %v; want %s", again, err, first.ID)
	}
	if other, err := f.getOrCreate(t, tx, 1, "L-1", day); err != nil || other.ID == first.ID {
		t.Fatalf("same code on another product = %+v, %v; want another lot", other, err)
	}

	var conflict *inventory.BatchExpiryConflictError
	_, err = f.getOrCreate(t, tx, 0, "L-1", day.AddDate(0, 0, 1))
	if !errors.Is(err, inventory.ErrBatchExpiryConflict) || !errors.As(err, &conflict) || !conflict.RegisteredExpiresOn.Equal(day) {
		t.Fatalf("other expiry: error = %v, want a conflict with %s", err, day)
	}

	f.products[0] = uuid.New()
	if _, err := f.getOrCreate(t, tx, 0, "L-1", day); !errors.Is(err, inventory.ErrProductNotFound) {
		t.Fatalf("unknown product: error = %v, want ErrProductNotFound", err)
	}
}

func TestSellStockSplitsAcrossLotsByExpiry(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)
	f.trackLots(t, tx, 0)
	// The later lot is registered first, so only the expiry can order them.
	b := f.stockedLot(t, tx, 0, "B", 60, 20_000, 200*cost)
	a := f.stockedLot(t, tx, 0, "A", 10, 10_000, 100*cost)
	expired := f.stockedLot(t, tx, 0, "OLD", -1, 5_000, 50*cost)

	suggestion, err := inventory.SuggestFEFO(f.ctx(t), tx, f.tenantID, f.products[0], f.locationID, 15_000)
	wantPicks := []inventory.BatchPick{{BatchID: a, QtyMilli: 10_000}, {BatchID: b, QtyMilli: 5_000}}
	gotPicks := make([]inventory.BatchPick, len(suggestion.Picks))
	for i, p := range suggestion.Picks {
		gotPicks[i] = p.BatchPick
	}
	if err != nil || suggestion.MissingMilli != 0 || !slices.Equal(gotPicks, wantPicks) || suggestion.Picks[0].LotCode != "A" {
		t.Fatalf("SuggestFEFO() = %+v, %v; want %+v", suggestion, err, wantPicks)
	}

	got, err := f.sell(t, tx, f.line(0, 15_000))
	if err != nil {
		t.Fatalf("sell: %v", err)
	}
	requireSold(t, got, sold{0, a, 10_000, 100 * cost}, sold{0, b, 5_000, 200 * cost})
	f.requireBalanceAndAvgCost(t, tx, 0, &a, 0, 100*cost)
	f.requireBalanceAndAvgCost(t, tx, 0, &b, 15_000, 200*cost)

	// The product's tenant allows negative stock, but lots never do, and the
	// expired lot does not count as available.
	var insufficient *inventory.InsufficientStockError
	_, err = f.sell(t, tx, f.line(0, 10_000), f.line(0, 6_000))
	if !errors.As(err, &insufficient) || insufficient.AvailableMilli != 5_000 || insufficient.RequestedMilli != 6_000 {
		t.Fatalf("oversell: error = %v, want 5000 of 6000 available", err)
	}
	f.requireBalance(t, tx, 0, &b, 15_000)
	f.requireBalance(t, tx, 0, &expired, 5_000)

	suggestion, err = inventory.SuggestFEFO(f.ctx(t), tx, f.tenantID, f.products[0], f.locationID, 16_000)
	if err != nil || suggestion.MissingMilli != 1_000 {
		t.Fatalf("SuggestFEFO() = %+v, %v; want 1000 missing", suggestion, err)
	}
}

func TestSellStockReportsExpiredStock(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil, nil)
	for product := range 3 {
		f.trackLots(t, tx, product)
	}
	f.stockedLot(t, tx, 0, "OLD", -1, 5_000, cost)
	f.stockedLot(t, tx, 1, "OLD-A", -2, 2_000, cost)
	f.stockedLot(t, tx, 1, "OLD-B", -1, 3_000, cost)
	f.stockedLot(t, tx, 1, "GOOD", 10, 4_000, cost)
	f.stockedLot(t, tx, 2, "GOOD", 10, 4_000, cost)

	for name, c := range map[string]struct {
		product            int
		available, expired int64
	}{
		"only expired": {0, 0, 5_000},
		"partial":      {1, 4_000, 5_000},
		"no expired":   {2, 4_000, 0},
	} {
		var insufficient *inventory.InsufficientStockError
		_, err := f.sell(t, tx, f.line(c.product, 6_000))
		if !errors.As(err, &insufficient) || insufficient.AvailableMilli != c.available || insufficient.ExpiredMilli != c.expired {
			t.Errorf("%s: error = %#v, want %d available and %d expired", name, err, c.available, c.expired)
		}
	}
}

func TestSellStockWithPicks(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil, nil)
	f.trackLots(t, tx, 0)
	f.trackLots(t, tx, 1)
	a := f.stockedLot(t, tx, 0, "A", 10, 10_000, 100*cost)
	b := f.stockedLot(t, tx, 0, "B", 60, 10_000, 200*cost)
	expired := f.stockedLot(t, tx, 0, "OLD", -1, 5_000, 50*cost)
	empty := f.lot(t, tx, 0, "EMPTY", 90)
	depleted := f.stockedLot(t, tx, 0, "DEPLETED", 90, 1_000, cost)
	if _, err := f.sell(t, tx, f.line(0, 1_000, inventory.BatchPick{BatchID: depleted, QtyMilli: 1_000})); err != nil {
		t.Fatal(err)
	}
	depletedExpired := f.stockedLot(t, tx, 0, "DEPLETED-OLD", -1, 1_000, cost)
	f.writeOffAll(t, tx, 0, depletedExpired, 1_000)
	foreign := f.stockedLot(t, tx, 1, "X", 10, 10_000, 100*cost)
	pick := func(id uuid.UUID, qty int64) inventory.BatchPick {
		return inventory.BatchPick{BatchID: id, QtyMilli: qty}
	}

	for name, tt := range map[string]struct {
		line inventory.SaleLine
		want error
	}{
		"expired":           {f.line(0, 1_000, pick(expired, 1_000)), inventory.ErrBatchExpired},
		"another product":   {f.line(0, 1_000, pick(foreign, 1_000)), inventory.ErrBatchNotFound},
		"unknown":           {f.line(0, 1_000, pick(uuid.New(), 1_000)), inventory.ErrBatchNotFound},
		"never stocked":     {f.line(0, 1_000, pick(empty, 1_000)), inventory.ErrInsufficientStock},
		"depleted":          {f.line(0, 1_000, pick(depleted, 1_000)), inventory.ErrInsufficientStock},
		"depleted, expired": {f.line(0, 1_000, pick(depletedExpired, 1_000)), inventory.ErrBatchExpired},
		"too much":          {f.line(0, 11_000, pick(a, 11_000)), inventory.ErrInsufficientStock},
		"wrong sum":         {f.line(0, 2_000, pick(a, 1_000)), inventory.ErrInvalidMovement},
		"untracked product": {f.line(2, 1_000, pick(a, 1_000)), inventory.ErrBatchNotAllowed},
	} {
		if _, err := f.sell(t, tx, tt.line); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", name, err, tt.want)
		}
	}

	// The first line would take all of A if picks were not reserved first.
	got, err := f.sell(t, tx, f.line(0, 10_000), f.line(0, 4_000, pick(b, 1_000), pick(a, 3_000)))
	if err != nil {
		t.Fatalf("sell: %v", err)
	}
	requireSold(t, got,
		sold{0, a, 7_000, 100 * cost}, sold{0, b, 3_000, 200 * cost},
		sold{1, b, 1_000, 200 * cost}, sold{1, a, 3_000, 100 * cost})
	f.requireBalance(t, tx, 0, &a, 0)
	f.requireBalance(t, tx, 0, &b, 6_000)
}

func TestSellStockMixedCart(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, ptr(false), nil)
	f.trackLots(t, tx, 2)
	lot := f.stockedLot(t, tx, 2, "A", 10, 10_000, 30*cost)
	if _, err := f.apply(t, tx, f.purchase(0, nil, 1_000, 10*cost), f.purchase(1, nil, 1_000, 20*cost)); err != nil {
		t.Fatal(err)
	}

	got, err := f.sell(t, tx, f.line(2, 2_000), f.line(0, 3_000), f.line(1, 1_000), f.line(0, 500))
	if err != nil {
		t.Fatalf("sell: %v", err)
	}
	requireSold(t, got, sold{0, lot, 2_000, 30 * cost}, sold{1, uuid.Nil, 3_000, 10 * cost},
		sold{2, uuid.Nil, 1_000, 20 * cost}, sold{3, uuid.Nil, 500, 10 * cost})
	f.requireBalance(t, tx, 0, nil, -2_500)

	if _, err := f.sell(t, tx, f.line(1, 1)); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("product without negative stock: error = %v, want ErrInsufficientStock", err)
	}
	if _, err := f.sell(t, tx, inventory.SaleLine{LocationID: f.locationID, ProductID: uuid.New(), QtyMilli: 1}); !errors.Is(err, inventory.ErrProductNotFound) {
		t.Fatalf("unknown product: error = %v, want ErrProductNotFound", err)
	}
}

func TestApplyMovementsEnforcesLotTracking(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)
	f.trackLots(t, tx, 0)
	lot := f.lot(t, tx, 1, "A", 10)

	if _, err := f.apply(t, tx, f.purchase(0, nil, 1_000, cost)); !errors.Is(err, inventory.ErrBatchRequired) {
		t.Errorf("no lot: error = %v, want ErrBatchRequired", err)
	}
	if _, err := f.apply(t, tx, f.purchase(1, &lot, 1_000, cost)); !errors.Is(err, inventory.ErrBatchNotAllowed) {
		t.Errorf("lot on an untracked product: error = %v, want ErrBatchNotAllowed", err)
	}
	err := f.do(t, tx, func(ctx context.Context, tx pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, tx, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{
			{LocationID: f.locationID, ProductID: f.products[0], QtyMilli: 1_000},
		})
	})
	if !errors.Is(err, inventory.ErrBatchRequired) {
		t.Errorf("initial stock without a lot: error = %v, want ErrBatchRequired", err)
	}
}

func TestMovementsRejectLotsThatAreNotTheProducts(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	other := seed(t, tx, true, nil)
	f := seed(t, tx, true, nil, nil)
	f.trackLots(t, tx, 0)

	for name, lot := range map[string]uuid.UUID{
		"unknown":         uuid.New(),
		"another tenant":  other.lot(t, tx, 0, "A", 10),
		"another product": f.lot(t, tx, 1, "A", 10),
	} {
		if _, err := f.apply(t, tx, f.purchase(0, &lot, 1_000, cost)); !errors.Is(err, inventory.ErrBatchNotFound) {
			t.Errorf("%s: ApplyMovements error = %v, want ErrBatchNotFound", name, err)
		}
		// Without stock, only the balance names the lot.
		for _, qty := range []int64{0, 1_000} {
			err := f.do(t, tx, func(ctx context.Context, tx pgx.Tx) error {
				return inventory.ApplyInitialStock(ctx, tx, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{
					{LocationID: f.locationID, ProductID: f.products[0], BatchID: &lot, QtyMilli: qty, UnitCostMicros: cost},
				})
			})
			if !errors.Is(err, inventory.ErrBatchNotFound) {
				t.Errorf("%s: ApplyInitialStock of %d error = %v, want ErrBatchNotFound", name, qty, err)
			}
		}
	}
}

// TestExpiryBoundaryIsMidnightInBogota checks the instant a lot expires, and
// that sales and the trigger agree with it today.
func TestExpiryBoundaryIsMidnightInBogota(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)

	for instant, want := range map[string]bool{
		"2027-03-10T05:00:00Z": false,
		"2027-03-11T04:59:59Z": false,
		"2027-03-11T05:00:00Z": true,
		"2027-03-11T05:01:00Z": true,
	} {
		var expired bool
		if err := tx.QueryRow(t.Context(), "SELECT '2027-03-10'::date < business_date($1::text::timestamptz)", instant).Scan(&expired); err != nil {
			t.Fatal(err)
		}
		if expired != want {
			t.Errorf("lot of 2027-03-10 at %s: expired = %t, want %t", instant, expired, want)
		}
	}

	f.trackLots(t, tx, 0)
	yesterday := f.stockedLot(t, tx, 0, "YESTERDAY", -1, 1_000, cost)
	if _, err := f.sell(t, tx, f.line(0, 1_000)); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("only expired stock: error = %v, want ErrInsufficientStock", err)
	}
	today := f.stockedLot(t, tx, 0, "TODAY", 0, 1_000, cost)
	got, err := f.sell(t, tx, f.line(0, 1_000))
	if err != nil {
		t.Fatalf("sell a lot that expires today: %v", err)
	}
	requireSold(t, got, sold{0, today, 1_000, cost})
	f.requireBalance(t, tx, 0, &yesterday, 1_000)
}

// TestDatabaseBlocksExpiredAndUntrackedStock writes movements with plain SQL, as
// code that skips this package would.
func TestDatabaseBlocksExpiredAndUntrackedStock(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)
	f.trackLots(t, tx, 0)
	expired := f.stockedLot(t, tx, 0, "OLD", -1, 9_000, cost)
	fresh := f.stockedLot(t, tx, 0, "NEW", 0, 9_000, cost)
	users := make(map[string]*uuid.UUID)
	for _, role := range []string{"admin", "cashier"} {
		f.must(t, tx, func(ctx context.Context, tx pgx.Tx) error {
			user, err := store.New(tx).CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
				TenantID: f.tenantID, FullName: role, Role: role, PasswordHash: "not-a-real-hash",
			})
			users[role] = &user.ID
			return err
		})
	}

	insert := func(batch *uuid.UUID, typ, source string, authorizedBy *uuid.UUID) error {
		var sourceID, reason any
		if source == "sale" {
			sourceID = uuid.New()
		} else {
			reason = "test"
		}
		return f.do(t, tx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
INSERT INTO inventory_movements (tenant_id, location_id, product_id, batch_id, movement_type, quantity_delta,
    unit_cost, created_by, authorized_by, source_type, source_id, reason, balance_after, avg_cost_before, avg_cost_after)
VALUES ($1, $2, $3, $4, $5, -1, 1, $6, $7, $8, $9, $10, 0, 1, 1)`,
				f.tenantID, f.locationID, f.products[0], batch, typ, f.userID, authorizedBy, source, sourceID, reason)
			return err
		})
	}

	const blocked = "inventory_movements_expired_batch_blocked"
	requireConstraint(t, insert(&expired, "sale_out", "sale", nil), blocked)
	requireConstraint(t, insert(&expired, "sale_out", "sale", &f.userID), blocked)
	requireConstraint(t, insert(&expired, "writeoff", "adjustment", nil), blocked)
	requireConstraint(t, insert(&expired, "adjustment_out", "adjustment", &f.userID), blocked)
	requireConstraint(t, insert(&expired, "adjustment_out", "supplier_return", nil), blocked)
	requireConstraint(t, insert(&expired, "writeoff", "adjustment", users["cashier"]), blocked)
	requireConstraint(t, insert(&expired, "adjustment_out", "supplier_return", users["cashier"]), blocked)
	requireConstraint(t, insert(&fresh, "adjustment_out", "supplier_return", nil), "inventory_movements_supplier_return_valid")
	requireConstraint(t, insert(nil, "sale_out", "sale", nil), "inventory_movements_batch_required")
	for _, err := range []error{
		insert(&fresh, "sale_out", "sale", nil),
		insert(&expired, "writeoff", "adjustment", &f.userID),
		insert(&expired, "writeoff", "adjustment", users["admin"]),
		insert(&expired, "adjustment_out", "supplier_return", &f.userID),
	} {
		if err != nil {
			t.Errorf("allowed movement: %v", err)
		}
	}

	if _, err := f.apply(t, tx, f.movement(0, &expired, inventory.MovementWriteoff, -1_000)); !errors.Is(err, inventory.ErrBatchExpired) {
		t.Errorf("ApplyMovements on an expired lot: error = %v, want ErrBatchExpired", err)
	}
	err := f.do(t, tx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE stock_balances SET quantity = -1 WHERE batch_id = $1", fresh)
		return err
	})
	requireConstraint(t, err, "stock_balances_batch_non_negative")
}

func TestDisposeBatch(t *testing.T) {
	const pin = "482159"
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)
	f.trackLots(t, tx, 0)
	expired := f.stockedLot(t, tx, 0, "OLD", -1, 10_000, 75*cost)
	f.must(t, tx, func(ctx context.Context, tx pgx.Tx) error {
		return auth.AssignPIN(ctx, tx, f.tenantID, f.userID, auth.RoleOwner, pin)
	})
	approval, err := auth.ApproveByPIN(f.ctx(t), tx, f.tenantID, f.userID, pin)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	dispose := func(approval auth.Approval, in inventory.BatchDisposalInput) (inventory.BatchDisposalResult, error) {
		return inventory.DisposeBatch(f.ctx(t), tx, approval, in)
	}
	writeoff := inventory.BatchDisposalInput{
		ID: uuid.New(), LocationID: f.locationID, BatchID: expired,
		Kind: inventory.DisposalWriteoff, QtyMilli: 4_000, Reason: "  expired  ",
	}

	if _, err := dispose(auth.Approval{}, writeoff); !errors.Is(err, auth.ErrInvalidPIN) {
		t.Fatalf("without an approval: error = %v, want ErrInvalidPIN", err)
	}
	got, err := dispose(approval, writeoff)
	if err != nil || got.MovementID != writeoff.ID || got.AuthorizedBy != f.userID ||
		got.UnitCostMicros != 75*cost || got.BalanceAfterMilli != 6_000 {
		t.Fatalf("writeoff = %+v, %v", got, err)
	}
	supplierReturn := writeoff
	supplierReturn.ID = uuid.New()
	supplierReturn.Kind = inventory.DisposalSupplierReturn
	supplierReturn.QtyMilli = 6_000
	if _, err := dispose(approval, supplierReturn); err != nil {
		t.Fatalf("supplier return: %v", err)
	}
	f.requireBalanceAndAvgCost(t, tx, 0, &expired, 0, 75*cost)

	// The repeated request wins over the lack of stock.
	if _, err := dispose(approval, writeoff); !errors.Is(err, inventory.ErrDuplicateDisposalID) {
		t.Fatalf("repeated ID: error = %v, want ErrDuplicateDisposalID", err)
	}
	more := writeoff
	more.ID = uuid.New()
	if _, err := dispose(approval, more); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("more than the stock: error = %v, want ErrInsufficientStock", err)
	}
	more.LocationID = uuid.New()
	if _, err := dispose(approval, more); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("location without the lot: error = %v, want ErrInsufficientStock", err)
	}
	more.BatchID = uuid.New()
	if _, err := dispose(approval, more); !errors.Is(err, inventory.ErrBatchNotFound) {
		t.Fatalf("unknown lot: error = %v, want ErrBatchNotFound", err)
	}

	page, err := inventory.ListProductMovements(f.ctx(t), tx, f.tenantID, f.products[0], inventory.KardexFilter{})
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("kardex = %+v, %v; want 3 movements", page, err)
	}
	for i, source := range []inventory.SourceType{inventory.SourceSupplierReturn, inventory.SourceAdjustment} {
		m := page.Items[i]
		if m.Source.Type != source || m.AuthorizedBy == nil || *m.AuthorizedBy != f.userID || *m.AuthorizedByName != "Test Owner" ||
			*m.Reason != "expired" || *m.LotCode != "OLD" || *m.BatchExpiresOn != f.day(t, tx, -1).Format(time.DateOnly) {
			t.Errorf("kardex row %d = %+v", i, m)
		}
	}
}

func TestConfigureLotTracking(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil)
	other := f
	f.must(t, tx, func(ctx context.Context, tx pgx.Tx) error {
		location, err := store.New(tx).CreateLocation(ctx, store.CreateLocationParams{TenantID: f.tenantID, Name: "Second"})
		other.locationID = location.ID
		return err
	})
	if _, err := f.apply(t, tx,
		f.purchase(0, nil, 7_000, 123_456_789), other.purchase(0, nil, 3_000, 200*cost),
	); err != nil {
		t.Fatal(err)
	}
	assign := func(f fixture, code string, days int, qty int64) inventory.LotAssignment {
		return inventory.LotAssignment{LocationID: f.locationID, LotCode: code, ExpiresOn: f.day(t, tx, days), QtyMilli: qty}
	}
	// Both locations share lot A, which already expired.
	on := inventory.LotTrackingInput{RequiresLot: true, IsMedicine: true, Assignments: []inventory.LotAssignment{
		assign(f, "b", 90, 5_000), assign(f, "a", -5, 2_000), assign(other, "A", -5, 3_000),
	}}

	if _, err := f.configure(t, tx, 0, on); !errors.Is(err, inventory.ErrLotsModuleDisabled) {
		t.Fatalf("without the module: error = %v, want ErrLotsModuleDisabled", err)
	}
	f.enableLotsModule(t, tx)

	var invalid *inventory.ValidationError
	if _, err := f.configure(t, tx, 0, inventory.LotTrackingInput{IsMedicine: true}); !errors.As(err, &invalid) {
		t.Fatalf("medicine without lots: error = %v, want a ValidationError", err)
	}
	for name, assignments := range map[string][]inventory.LotAssignment{
		"none":         nil,
		"one location": on.Assignments[:2],
		"too much":     append(slices.Clone(on.Assignments), assign(f, "C", 90, 1)),
		"empty location": append(slices.Clone(on.Assignments), inventory.LotAssignment{
			LocationID: uuid.New(), LotCode: "C", ExpiresOn: f.day(t, tx, 90), QtyMilli: 1,
		}),
	} {
		var mismatch *inventory.LotAssignmentMismatchError
		_, err := f.configure(t, tx, 0, inventory.LotTrackingInput{RequiresLot: true, Assignments: assignments})
		if !errors.As(err, &mismatch) || len(mismatch.Unbatched) != 2 {
			t.Fatalf("%s: error = %v, want a mismatch with both locations", name, err)
		}
	}

	got, err := f.configure(t, tx, 0, on)
	if err != nil || !got.RequiresLot || !got.IsMedicine {
		t.Fatalf("turn on = %+v, %v", got, err)
	}
	batches, err := inventory.ListProductBatches(f.ctx(t), tx, f.tenantID, f.products[0], true)
	if err != nil || len(batches.Balances) != 3 {
		t.Fatalf("lots = %+v, %v; want 3 balances", batches, err)
	}
	// (7 x 123.456789 + 3 x 200) / 10
	if batches.OnHand != "10.000" || batches.Sellable != "5.000" || batches.Expired != "5.000" || *batches.AvgCost != "146.419752" {
		t.Errorf("totals = %+v (avg %s)", batches, *batches.AvgCost)
	}
	for _, b := range batches.Balances {
		want := "123.456789"
		if b.LocationID == other.locationID {
			want = "200.000000"
		}
		if *b.AvgCost != want {
			t.Errorf("lot %s at %s: avg cost = %s, want %s", *b.LotCode, b.LocationName, *b.AvgCost, want)
		}
	}
	f.requireBalance(t, tx, 0, nil, 0)
	other.requireBalance(t, tx, 0, nil, 0)

	if noCosts, err := inventory.ListProductBatches(f.ctx(t), tx, f.tenantID, f.products[0], false); err != nil ||
		noCosts.AvgCost != nil || noCosts.Balances[0].AvgCost != nil {
		t.Errorf("without costs = %+v, %v", noCosts, err)
	}
	for within, want := range map[int32]int{0: 2, 89: 2, 90: 3} {
		expiring, err := inventory.ListExpiringBatches(f.ctx(t), tx, f.tenantID, inventory.ExpiringFilter{WithinDays: within})
		if err != nil || expiring.Total != int64(want) || len(expiring.Items) != want ||
			expiring.Items[0].LotCode != "A" || expiring.Items[0].DaysLeft != -5 {
			t.Errorf("expiring within %d days = %+v, %v; want %d", within, expiring, err, want)
		}
	}
	expiring, err := inventory.ListExpiringBatches(f.ctx(t), tx, f.tenantID, inventory.ExpiringFilter{WithinDays: 90, LocationID: &other.locationID})
	if err != nil || len(expiring.Items) != 1 || expiring.Items[0].Quantity != "3.000" {
		t.Errorf("expiring at one location = %+v, %v", expiring, err)
	}

	if _, err := f.configure(t, tx, 0, on); !errors.As(err, &invalid) || invalid.Field != "assignments" {
		t.Errorf("assignments while already on: error = %v, want a ValidationError", err)
	}
	if got, err := f.configure(t, tx, 0, inventory.LotTrackingInput{RequiresLot: true}); err != nil || got.IsMedicine {
		t.Errorf("no longer a medicine = %+v, %v", got, err)
	}
	if _, err := f.configure(t, tx, 0, inventory.LotTrackingInput{}); !errors.Is(err, inventory.ErrActiveBatchStockExists) {
		t.Errorf("turn off with stock: error = %v, want ErrActiveBatchStockExists", err)
	}
}

func TestConfigureLotTrackingRejectsNegativeStockAndTurnsOffWhenEmpty(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seed(t, tx, true, nil, nil)
	f.enableLotsModule(t, tx)
	if _, err := f.apply(t, tx, f.movement(0, nil, inventory.MovementSaleOut, -2_000)); err != nil {
		t.Fatal(err)
	}
	var negative *inventory.NegativeStockBlocksLotTrackingError
	_, err := f.configure(t, tx, 0, inventory.LotTrackingInput{RequiresLot: true})
	if !errors.As(err, &negative) || !slices.Equal(negative.Locations, []inventory.LocationStock{{LocationID: f.locationID, QtyMilli: -2_000}}) {
		t.Fatalf("negative stock: error = %v (%+v)", err, negative)
	}

	f.trackLots(t, tx, 1)
	f.stockedLot(t, tx, 1, "A", 10, 1_000, cost)
	setFlag := func(product int, on bool) error {
		return f.do(t, tx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE products SET requires_lot = $1 WHERE id = $2", on, f.products[product])
			return err
		})
	}
	requireConstraint(t, setFlag(0, true), "products_unbatched_stock_assigned")
	requireConstraint(t, setFlag(1, false), "products_batch_stock_empty")

	if _, err := f.sell(t, tx, f.line(1, 1_000)); err != nil {
		t.Fatal(err)
	}
	if got, err := f.configure(t, tx, 1, inventory.LotTrackingInput{}); err != nil || got.RequiresLot {
		t.Fatalf("turn off = %+v, %v", got, err)
	}
	if _, err := f.apply(t, tx, f.purchase(1, nil, 1_000, cost)); err != nil {
		t.Fatalf("purchase after turning off: %v", err)
	}
}

func TestLotsOfAnotherTenantAreNotFound(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	victim, attacker := seed(t, tx, true, nil), seed(t, tx, true, nil)
	victim.trackLots(t, tx, 0)
	attacker.trackLots(t, tx, 0)
	lot := victim.stockedLot(t, tx, 0, "A", 10, 1_000, cost)

	_, err := attacker.sell(t, tx, attacker.line(0, 1_000, inventory.BatchPick{BatchID: lot, QtyMilli: 1_000}))
	if !errors.Is(err, inventory.ErrBatchNotFound) {
		t.Errorf("sell: error = %v, want ErrBatchNotFound", err)
	}
	_, err = inventory.DisposeBatch(attacker.ctx(t), tx, auth.Approval{}, inventory.BatchDisposalInput{
		ID: uuid.New(), LocationID: victim.locationID, BatchID: lot, Kind: inventory.DisposalWriteoff, QtyMilli: 1, Reason: "x",
	})
	if !errors.Is(err, inventory.ErrBatchNotFound) {
		t.Errorf("dispose: error = %v, want ErrBatchNotFound", err)
	}
	attacker.products[0] = victim.products[0]
	if _, err := attacker.configure(t, tx, 0, inventory.LotTrackingInput{}); !errors.Is(err, inventory.ErrProductNotFound) {
		t.Errorf("configure: error = %v, want ErrProductNotFound", err)
	}
}

// race runs fn in workers goroutines at once and returns their errors.
func race(workers int, fn func(worker int) error) []error {
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			<-start
			errs[w] = fn(w)
		})
	}
	close(start)
	wg.Wait()
	return errs
}

// TestConcurrentSalesNeverOversellLots sells carts that list two lot-tracked
// products and an untracked one in random order, for more stock than there is.
func TestConcurrentSalesNeverOversellLots(t *testing.T) {
	const workers, rounds = 16, 5
	pool := appPool(t, workers+2)
	f := seed(t, pool, true, nil, nil, nil)
	shop := f.openCheckout(t, pool)
	lots := make(map[int][]uuid.UUID)
	for p := range 2 {
		f.trackLots(t, pool, p)
		// 60 units for the 80 sales of one unit each. The odd sizes make sales
		// split across lots.
		for i, qty := range []int64{10_500, 20_500, 29_000} {
			lots[p] = append(lots[p], f.stockedLot(t, pool, p, string(rune('A'+i)), 10*(i+1), qty, cost))
		}
	}

	var mu sync.Mutex
	succeeded := 0
	for _, err := range race(workers, func(w int) error {
		rng := rand.New(rand.NewPCG(uint64(w), 44)) //nolint:gosec // G404: test shuffling, not security.
		for range rounds {
			cart := []inventory.SaleLine{f.line(0, 1_000), f.line(1, 1_000), f.line(2, 1_000)}
			rng.Shuffle(len(cart), func(i, j int) { cart[i], cart[j] = cart[j], cart[i] })
			err := shop.sell(t, pool, cart...)
			if errors.Is(err, inventory.ErrInsufficientStock) {
				continue
			}
			if err != nil {
				return err
			}
			mu.Lock()
			succeeded++
			mu.Unlock()
		}
		return nil
	}) {
		if err != nil {
			t.Errorf("sell: %v", err)
		}
	}

	if succeeded != 60 {
		t.Errorf("sales = %d, want exactly the 60 that fit", succeeded)
	}
	for p, ids := range lots {
		for _, id := range ids {
			f.requireBalance(t, pool, p, &id, 0)
		}
	}
	f.requireBalance(t, pool, 2, nil, -int64(succeeded)*1_000)
}

// TestConcurrentSalesWhileTurningLotTrackingOn keeps selling while the stock
// moves into lots.
func TestConcurrentSalesWhileTurningLotTrackingOn(t *testing.T) {
	const sellers, rounds, stock = 8, 15, 1_000_000
	pool := appPool(t, sellers+3)
	f := seed(t, pool, true, nil, nil)
	shop := f.openCheckout(t, pool)
	f.enableLotsModule(t, pool)
	if _, err := f.apply(t, pool, f.purchase(0, nil, stock, 100*cost)); err != nil {
		t.Fatal(err)
	}
	expiresOn := f.day(t, pool, 30)

	for i, err := range race(sellers+1, func(w int) error {
		if w < sellers {
			for range rounds {
				if err := shop.sell(t, pool, f.line(1, 1_000), f.line(0, 1_000)); err != nil {
					return err
				}
			}
			return nil
		}
		// Assign whatever the last answer said is there, until no sale got in
		// between.
		in := inventory.LotTrackingInput{RequiresLot: true}
		for {
			_, err := f.configure(t, pool, 0, in)
			var mismatch *inventory.LotAssignmentMismatchError
			if errors.Is(err, inventory.ErrProductBusy) {
				continue
			}
			if !errors.As(err, &mismatch) {
				return err
			}
			in.Assignments = []inventory.LotAssignment{{
				LocationID: f.locationID, LotCode: "A", ExpiresOn: expiresOn, QtyMilli: mismatch.Unbatched[0].QtyMilli,
			}}
		}
	}) {
		if err != nil {
			t.Errorf("worker %d: %v", i, err)
		}
	}

	lot, err := f.getOrCreate(t, pool, 0, "A", expiresOn)
	if err != nil {
		t.Fatal(err)
	}
	f.requireBalance(t, pool, 0, nil, 0)
	f.requireBalanceAndAvgCost(t, pool, 0, &lot.ID, stock-sellers*rounds*1_000, 100*cost)
}

// TestConfigureLotTrackingGivesUpOnABusyProduct keeps the product locked as
// sales do, in one long transaction and in many short ones that overlap.
func TestConfigureLotTrackingGivesUpOnABusyProduct(t *testing.T) {
	pool := appPool(t, 8)
	f := seed(t, pool, true, nil, nil)
	f.enableLotsModule(t, pool)

	share := func(t *testing.T, product int) pgx.Tx {
		t.Helper()
		tx := rolledBack(t, pool)
		if _, err := tx.Exec(t.Context(), "SELECT set_config('app.current_tenant_id', $1, true)", f.tenantID.String()); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(t.Context(), "SELECT 1 FROM products WHERE id = $1 FOR SHARE", f.products[product])
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("lock product: %v, %v", tag, err)
		}
		return tx
	}
	for product, tt := range []struct {
		name  string
		renew bool
	}{{"one long sale", false}, {"overlapping short sales", true}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			held := share(t, product)
			configured := make(chan error, 1)
			ctx := f.ctx(t)
			go func() {
				_, err := inventory.ConfigureLotTracking(ctx, pool, f.products[product], inventory.LotTrackingInput{RequiresLot: true})
				configured <- err
			}()

			deadline := time.After(20 * time.Second)
			tick := time.NewTicker(50 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case err := <-configured:
					if !errors.Is(err, inventory.ErrProductBusy) {
						t.Errorf("error = %v, want ErrProductBusy", err)
					}
					return
				case <-deadline:
					t.Fatal("still waiting for the product")
				case <-tick.C:
					if tt.renew {
						next := share(t, product)
						if err := held.Rollback(t.Context()); err != nil {
							t.Fatal(err)
						}
						held = next
					}
				}
			}
		})
	}
}

func TestConcurrentGetOrCreateBatch(t *testing.T) {
	const workers = 12
	pool := appPool(t, workers+2)
	f := seed(t, pool, true, nil)
	days := []time.Time{f.day(t, pool, 30), f.day(t, pool, 60)}

	batches := make([]inventory.Batch, workers)
	errs := race(workers, func(w int) error {
		var err error
		batches[w], err = f.getOrCreate(t, pool, 0, "A", days[w%2])
		return err
	})
	// One of the two dates won; everyone with the other one is told which.
	var winner *inventory.Batch
	for w, err := range errs {
		if err == nil {
			winner = &batches[w]
		}
	}
	if winner == nil {
		t.Fatalf("no worker created the lot: %v", errs)
	}
	for w, err := range errs {
		var conflict *inventory.BatchExpiryConflictError
		if days[w%2].Equal(winner.ExpiresOn) {
			if err != nil || batches[w].ID != winner.ID {
				t.Errorf("worker %d = %+v, %v; want lot %s", w, batches[w], err, winner.ID)
			}
		} else if !errors.As(err, &conflict) || !conflict.RegisteredExpiresOn.Equal(winner.ExpiresOn) {
			t.Errorf("worker %d: error = %v, want a conflict with %s", w, err, winner.ExpiresOn)
		}
	}
}
