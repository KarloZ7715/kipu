package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// movementParams returns a movement of owner's product at owner's main
// location, without a lot, at a unit cost of 1250.5.
func movementParams(owner seededUser, movementType, delta string) store.CreateMovementParams {
	sourceType := "adjustment"
	var sourceID *uuid.UUID
	var reason *string
	switch movementType {
	case "initial_stock":
		sourceType = "catalog_import"
	case "purchase_in":
		sourceType = "purchase"
		id := uuid.New()
		sourceID = &id
	case "sale_out", "return_in":
		sourceType = "sale"
		id := uuid.New()
		sourceID = &id
	case "purchase_reversal":
		sourceType = "purchase_reversal"
		id := uuid.New()
		sourceID = &id
		r := "test reversal"
		reason = &r
	case "adjustment_in", "adjustment_out", "writeoff", "cost_adjustment":
		r := "test adjustment"
		reason = &r
	}
	return store.CreateMovementParams{
		TenantID:      owner.tenantID,
		LocationID:    owner.locationID,
		ProductID:     owner.productID,
		MovementType:  movementType,
		QuantityDelta: numeric(delta),
		UnitCost:      numeric("1250.5"),
		CreatedBy:     owner.userID,
		SourceType:    &sourceType,
		SourceID:      sourceID,
		Reason:        reason,
		BalanceAfter:  numeric(delta),
		AvgCostBefore: numeric("1250.5"),
		AvgCostAfter:  numeric("1250.5"),
	}
}

// balanceKey identifies owner's balance of its product at its main location.
func balanceKey(owner seededUser, batchID *uuid.UUID) store.LockStockBalanceParams {
	return store.LockStockBalanceParams{
		TenantID:   owner.tenantID,
		LocationID: owner.locationID,
		ProductID:  owner.productID,
		BatchID:    batchID,
	}
}

func ensureBalance(ctx context.Context, t *testing.T, q *store.Queries, owner seededUser, batchID *uuid.UUID) {
	t.Helper()

	if err := q.EnsureStockBalance(ctx, store.EnsureStockBalanceParams(balanceKey(owner, batchID))); err != nil {
		t.Fatalf("ensure stock balance: %v", err)
	}
}

// createBatch registers a lot of owner's product that expires in 2099.
func createBatch(ctx context.Context, t *testing.T, q *store.Queries, owner seededUser) uuid.UUID {
	t.Helper()

	if err := q.EnsureInventoryBatch(ctx, batchParams(owner, "L-1")); err != nil {
		t.Fatalf("create lot: %v", err)
	}
	batch, err := q.GetInventoryBatchByLot(ctx, store.GetInventoryBatchByLotParams{
		TenantID: owner.tenantID, ProductID: owner.productID, LotCode: "L-1",
	})
	if err != nil {
		t.Fatalf("get lot: %v", err)
	}
	return batch.ID
}

func batchParams(owner seededUser, lotCode string) store.EnsureInventoryBatchParams {
	return store.EnsureInventoryBatchParams{
		TenantID: owner.tenantID, ProductID: owner.productID, LotCode: lotCode,
		ExpiresOn: pgtype.Date{Time: time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC), Valid: true},
		CreatedBy: owner.userID,
	}
}

// seedStock adds one initial_stock movement, its unbatched balance, and a lot to
// owner's tenant (after seedCatalog) and leaves the transaction scoped to it.
func seedStock(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	q := store.New(tx)

	mov, err := q.CreateMovement(ctx, movementParams(owner, "initial_stock", "10"))
	if err != nil {
		t.Fatalf("create movement: %v", err)
	}
	owner.movementID = mov.ID
	owner.batchID = createBatch(ctx, t, q, owner)
	ensureBalance(ctx, t, q, owner, nil)
	return owner
}

func seedInventoryOwner(ctx context.Context, t *testing.T, tx pgx.Tx, prefix string) seededUser {
	t.Helper()

	return seedCatalog(ctx, t, tx, seedUser(ctx, t, tx, prefix+"-"+uuid.NewString()+"@example.com"))
}

func TestMovementsAreAppendOnly(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name string
		sql  string
	}{
		{name: "update quantity", sql: "UPDATE inventory_movements SET quantity_delta = 99 WHERE tenant_id = $1"},
		{name: "update reason", sql: "UPDATE inventory_movements SET reason = 'edited' WHERE tenant_id = $1"},
		{name: "update source_id", sql: "UPDATE inventory_movements SET source_id = NULL WHERE tenant_id = $1"},
		{name: "delete", sql: "DELETE FROM inventory_movements WHERE tenant_id = $1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				// The tenant's own movement: append-only holds inside a tenant too.
				owner := seedStock(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "append"))

				_, err := tx.Exec(ctx, tt.sql, owner.tenantID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}

func TestMovementDeltaMustMatchType(t *testing.T) {
	pool := appPool(t)

	valid := []struct{ movementType, delta string }{
		{"initial_stock", "10"},
		{"purchase_in", "0.5"},
		{"return_in", "1"},
		{"adjustment_in", "2.250"},
		{"sale_out", "-1"},
		{"adjustment_out", "-0.001"},
		{"writeoff", "-3"},
		{"purchase_reversal", "-3"},
		{"cost_adjustment", "0"},
	}
	for _, tt := range valid {
		t.Run("valid "+tt.movementType, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedInventoryOwner(ctx, t, tx, "delta")

				got, err := store.New(tx).CreateMovement(ctx, movementParams(owner, tt.movementType, tt.delta))
				if err != nil {
					t.Fatalf("CreateMovement(%s, %s) error = %v", tt.movementType, tt.delta, err)
				}
				requireNumeric(ctx, t, tx, got.QuantityDelta, tt.delta)
				requireNumeric(ctx, t, tx, got.UnitCost, "1250.5")
			})
		})
	}

	invalid := []struct{ name, movementType, delta string }{
		{"inbound with negative delta", "purchase_in", "-1"},
		{"outbound with positive delta", "sale_out", "1"},
		{"zero inbound", "initial_stock", "0"},
		{"zero outbound", "writeoff", "0"},
		{"purchase reversal with positive delta", "purchase_reversal", "1"},
		{"cost adjustment with quantity", "cost_adjustment", "1"},
		{"unknown type", "transfer", "1"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedInventoryOwner(ctx, t, tx, "delta")

				_, err := store.New(tx).CreateMovement(ctx, movementParams(owner, tt.movementType, tt.delta))
				requirePgError(t, err, pgCheckViolation)
			})
		})
	}

	t.Run("negative unit cost", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedInventoryOwner(ctx, t, tx, "delta")
			params := movementParams(owner, "purchase_in", "1")
			params.UnitCost = numeric("-0.000001")

			_, err := store.New(tx).CreateMovement(ctx, params)
			requirePgError(t, err, pgCheckViolation)
		})
	})
}

func TestInventoryBatchesAreImmutable(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"UPDATE inventory_batches SET expires_on = '2199-01-01' WHERE tenant_id = $1",
		"DELETE FROM inventory_batches WHERE tenant_id = $1",
	} {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedStock(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "immutable"))
			_, err := tx.Exec(ctx, sql, owner.tenantID)
			requirePgError(t, err, pgInsufficientAccess)
		})
	}
}

func TestInventoryBatchLotCodeMustBeNormalized(t *testing.T) {
	pool := appPool(t)

	for _, code := range []string{"", "l-1", " L1", "L1 ", "-L1", "L#1", strings.Repeat("A", 41)} {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedInventoryOwner(ctx, t, tx, "lot-code")
			err := store.New(tx).EnsureInventoryBatch(ctx, batchParams(owner, code))
			requirePgError(t, err, pgCheckViolation)
		})
	}
}

func TestStockCannotUseTheLotOfAnotherProduct(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedStock(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "wrong-lot"))
		q := store.New(tx)
		other, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: owner.tenantID, Name: "Other", BaseUnit: "unit", MinStock: zeroQty,
		})
		if err != nil {
			t.Fatalf("create product: %v", err)
		}
		batch := owner.batchID
		owner.productID = other.ID

		err = q.EnsureStockBalance(ctx, store.EnsureStockBalanceParams(balanceKey(owner, &batch)))
		requirePgError(t, err, pgForeignKeyViolation)
	})
}

func TestMedicineRequiresLotTracking(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedInventoryOwner(ctx, t, tx, "medicine")
		_, err := store.New(tx).UpdateProductLotFlags(ctx, store.UpdateProductLotFlagsParams{
			TenantID: owner.tenantID, ID: owner.productID, IsMedicine: true,
		})
		requirePgError(t, err, pgCheckViolation)
	})
}

func TestStockBalanceIsUniquePerLocationProductAndBatch(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedInventoryOwner(ctx, t, tx, "balance")
		q := store.New(tx)
		batch := createBatch(ctx, t, q, owner)

		// Ensuring twice is a no-op, with and without a lot.
		for range 2 {
			ensureBalance(ctx, t, q, owner, nil)
			ensureBalance(ctx, t, q, owner, &batch)
		}

		balances, err := q.ListProductStockBalances(ctx, store.ListProductStockBalancesParams{
			TenantID: owner.tenantID, ProductID: owner.productID,
		})
		if err != nil {
			t.Fatalf("ListProductStockBalances() error = %v", err)
		}
		if len(balances) != 2 {
			t.Fatalf("balances = %d, want 2 (one without a lot, one for the lot)", len(balances))
		}
		if balances[0].BatchID != nil || balances[1].BatchID == nil || *balances[1].BatchID != batch {
			t.Errorf("batch ids = %v, %v; want nil then %s", balances[0].BatchID, balances[1].BatchID, batch)
		}
		requireNumeric(ctx, t, tx, balances[0].Quantity, "0")
		requireNumeric(ctx, t, tx, balances[0].AvgCost, "0")

		// Two NULL lots are the same key, so a plain insert is a duplicate.
		_, err = tx.Exec(ctx,
			"INSERT INTO stock_balances (tenant_id, location_id, product_id) VALUES ($1, $2, $3)",
			owner.tenantID, owner.locationID, owner.productID)
		requirePgError(t, err, pgUniqueViolation)
	})
}

func TestLockAndUpdateStockBalance(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedInventoryOwner(ctx, t, tx, "lock")
		q := store.New(tx)
		batch := createBatch(ctx, t, q, owner)
		ensureBalance(ctx, t, q, owner, nil)
		ensureBalance(ctx, t, q, owner, &batch)

		unbatched, err := q.LockStockBalance(ctx, balanceKey(owner, nil))
		if err != nil {
			t.Fatalf("LockStockBalance(no lot) error = %v", err)
		}
		if unbatched.BatchID != nil {
			t.Fatalf("LockStockBalance(no lot) batch = %v, want nil", unbatched.BatchID)
		}

		batched, err := q.LockStockBalance(ctx, balanceKey(owner, &batch))
		if err != nil {
			t.Fatalf("LockStockBalance(lot) error = %v", err)
		}
		if batched.BatchID == nil || *batched.BatchID != batch || batched.ID == unbatched.ID {
			t.Fatalf("LockStockBalance(lot) = %+v, want the lot's own balance", batched)
		}

		updated, err := q.UpdateStockBalance(ctx, store.UpdateStockBalanceParams{
			TenantID: owner.tenantID, ID: unbatched.ID, Quantity: numeric("-2.5"), AvgCost: numeric("1250.123456"),
		})
		if err != nil {
			t.Fatalf("UpdateStockBalance() error = %v", err)
		}
		// Negative stock is allowed by the schema; the tenant/product policy
		// is enforced by the caller.
		requireNumeric(ctx, t, tx, updated.Quantity, "-2.5")
		requireNumeric(ctx, t, tx, updated.AvgCost, "1250.123456")

		_, err = q.UpdateStockBalance(ctx, store.UpdateStockBalanceParams{
			TenantID: owner.tenantID, ID: unbatched.ID, Quantity: zeroQty, AvgCost: numeric("-1"),
		})
		requirePgError(t, err, pgCheckViolation)
	})
}

func TestSumMovementQuantityPerBalanceKey(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedInventoryOwner(ctx, t, tx, "sum")
		q := store.New(tx)
		batch := createBatch(ctx, t, q, owner)

		sum := func(batchID *uuid.UUID, want string) {
			t.Helper()
			got, err := q.SumMovementQuantity(ctx, store.SumMovementQuantityParams(balanceKey(owner, batchID)))
			if err != nil {
				t.Fatalf("SumMovementQuantity() error = %v", err)
			}
			requireNumeric(ctx, t, tx, got, want)
		}

		sum(nil, "0")

		lot := movementParams(owner, "purchase_in", "4")
		lot.BatchID = &batch
		for _, params := range []store.CreateMovementParams{
			movementParams(owner, "initial_stock", "10"),
			movementParams(owner, "sale_out", "-3.5"),
			lot,
		} {
			if _, err := q.CreateMovement(ctx, params); err != nil {
				t.Fatalf("create movement: %v", err)
			}
		}

		sum(nil, "6.5")
		sum(&batch, "4")
	})
}

func TestListProductMovementsFiltersAndLimits(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedStock(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "list"))
		q := store.New(tx)

		other, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: owner.tenantID, Name: "Ibuprofen 400 mg", BaseUnit: "unit", MinStock: zeroQty,
		})
		if err != nil {
			t.Fatalf("create product: %v", err)
		}
		otherOwner := owner
		otherOwner.productID = other.ID
		for _, params := range []store.CreateMovementParams{
			movementParams(owner, "sale_out", "-1"),
			movementParams(otherOwner, "initial_stock", "7"),
		} {
			if _, err := q.CreateMovement(ctx, params); err != nil {
				t.Fatalf("create movement: %v", err)
			}
		}

		all, err := q.ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID: owner.tenantID, ProductID: owner.productID, RowLimit: 50,
		})
		if err != nil {
			t.Fatalf("ListProductMovements() error = %v", err)
		}
		if len(all) != 2 {
			t.Fatalf("movements = %d, want the product's 2", len(all))
		}
		for _, m := range all {
			if m.ProductID != owner.productID {
				t.Errorf("movement of product %s listed, want only %s", m.ProductID, owner.productID)
			}
		}

		limited, err := q.ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID: owner.tenantID, ProductID: owner.productID, RowLimit: 1,
		})
		if err != nil {
			t.Fatalf("ListProductMovements(limit 1) error = %v", err)
		}
		if len(limited) != 1 {
			t.Errorf("movements with limit 1 = %d, want 1", len(limited))
		}
	})
}

func TestInventoryCannotReferenceAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name   string
		mutate func(p *store.CreateMovementParams, victim seededUser)
	}{
		{name: "location", mutate: func(p *store.CreateMovementParams, v seededUser) { p.LocationID = v.locationID }},
		{name: "product", mutate: func(p *store.CreateMovementParams, v seededUser) { p.ProductID = v.productID }},
		{name: "created_by", mutate: func(p *store.CreateMovementParams, v seededUser) { p.CreatedBy = v.userID }},
	}

	for _, tt := range tests {
		t.Run("movement "+tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)
				params := movementParams(attacker, "initial_stock", "1")
				tt.mutate(&params, victim)

				_, err := store.New(tx).CreateMovement(ctx, params)
				requirePgError(t, err, pgForeignKeyViolation)
			})
		})
	}

	balanceTests := []struct {
		name   string
		mutate func(p *store.EnsureStockBalanceParams, victim seededUser)
	}{
		{name: "location", mutate: func(p *store.EnsureStockBalanceParams, v seededUser) { p.LocationID = v.locationID }},
		{name: "product", mutate: func(p *store.EnsureStockBalanceParams, v seededUser) { p.ProductID = v.productID }},
	}

	for _, tt := range balanceTests {
		t.Run("balance "+tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)
				params := store.EnsureStockBalanceParams(balanceKey(attacker, ptr(uuid.New())))
				tt.mutate(&params, victim)

				err := store.New(tx).EnsureStockBalance(ctx, params)
				requirePgError(t, err, pgForeignKeyViolation)
			})
		})
	}
}

// Products with history are deactivated, never deleted: deleting one must not
// cascade into the kardex or its balances.
func TestProductWithStockCannotBeDeleted(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name string
		seed func(ctx context.Context, q *store.Queries, owner seededUser) error
	}{
		{name: "movement", seed: func(ctx context.Context, q *store.Queries, owner seededUser) error {
			_, err := q.CreateMovement(ctx, movementParams(owner, "initial_stock", "1"))
			return err
		}},
		{name: "balance", seed: func(ctx context.Context, q *store.Queries, owner seededUser) error {
			return q.EnsureStockBalance(ctx, store.EnsureStockBalanceParams(balanceKey(owner, nil)))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedInventoryOwner(ctx, t, tx, "delete")
				q := store.New(tx)
				if err := tt.seed(ctx, q, owner); err != nil {
					t.Fatalf("seed %s: %v", tt.name, err)
				}

				_, err := q.DeleteProduct(ctx, store.DeleteProductParams{TenantID: owner.tenantID, ID: owner.productID})
				requirePgError(t, err, pgForeignKeyViolation)
			})
		})
	}
}

func TestMovementOriginAndReasonConstraints(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name   string
		mutate func(p *store.CreateMovementParams)
	}{
		{
			name:   "missing source_type",
			mutate: func(p *store.CreateMovementParams) { p.SourceType = nil; p.SourceID = nil },
		},
		{
			name:   "missing avg_cost_after",
			mutate: func(p *store.CreateMovementParams) { p.AvgCostAfter = pgtype.Numeric{} },
		},
		{
			name:   "missing avg_cost_before",
			mutate: func(p *store.CreateMovementParams) { p.AvgCostBefore = pgtype.Numeric{} },
		},
		{
			name:   "negative avg_cost_before",
			mutate: func(p *store.CreateMovementParams) { p.AvgCostBefore = numeric("-1") },
		},
		{
			name: "purchase_reversal without source_id",
			mutate: func(p *store.CreateMovementParams) {
				s := "purchase_reversal"
				p.SourceType = &s
				p.SourceID = nil
			},
		},
		{
			name: "purchase_reversal without reason",
			mutate: func(p *store.CreateMovementParams) {
				p.MovementType = "purchase_reversal"
				p.QuantityDelta = numeric("-1")
			},
		},
		{
			name: "cost_adjustment without reason",
			mutate: func(p *store.CreateMovementParams) {
				p.MovementType = "cost_adjustment"
				p.QuantityDelta = numeric("0")
			},
		},
		{
			name: "cost_adjustment with another unit cost",
			mutate: func(p *store.CreateMovementParams) {
				r := "typo"
				p.MovementType = "cost_adjustment"
				p.QuantityDelta = numeric("0")
				p.Reason = &r
				p.UnitCost = numeric("1")
			},
		},
		{
			name: "purchase without source_id",
			mutate: func(p *store.CreateMovementParams) {
				s := "purchase"
				p.SourceType = &s
				p.SourceID = nil
			},
		},
		{
			name: "catalog_import with source_id",
			mutate: func(p *store.CreateMovementParams) {
				s := "catalog_import"
				id := uuid.New()
				p.SourceType = &s
				p.SourceID = &id
			},
		},
		{
			name: "adjustment without reason",
			mutate: func(p *store.CreateMovementParams) {
				p.MovementType = "adjustment_in"
				p.Reason = nil
			},
		},
		{
			name: "writeoff without reason",
			mutate: func(p *store.CreateMovementParams) {
				p.MovementType = "writeoff"
				p.QuantityDelta = numeric("-1")
				p.Reason = nil
			},
		},
		{
			name: "blank reason",
			mutate: func(p *store.CreateMovementParams) {
				r := "   "
				p.Reason = &r
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedInventoryOwner(ctx, t, tx, "origin-check")
				params := movementParams(owner, "initial_stock", "5")
				tt.mutate(&params)

				_, err := store.New(tx).CreateMovement(ctx, params)
				requirePgError(t, err, pgCheckViolation)
			})
		})
	}
}

func TestListProductMovementsJoinsAndTenantIsolation(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner, other := seedTwoTenants(ctx, t, tx)
		q := store.New(tx)

		// Seed a purchase in tenant A so ListProductMovements joins invoice & supplier.
		setTenant(ctx, t, tx, owner.tenantID)
		sup, err := q.CreateSupplier(ctx, store.CreateSupplierParams{
			TenantID: owner.tenantID, Name: "Distribuidora Norte",
		})
		if err != nil {
			t.Fatalf("create supplier: %v", err)
		}
		purchaseID := uuid.New()
		invNum := "FV-9001"
		if _, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
			TenantID:              owner.tenantID,
			ID:                    purchaseID,
			SupplierID:            sup.ID,
			LocationID:            owner.locationID,
			SupplierInvoiceNumber: &invNum,
			PurchasedOn:           pgtype.Date{Time: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC), Valid: true},
			FiscalProfileID:       owner.fiscalProfileID, SubtotalCents: 500_000, TotalCents: 500_000,
			CreatedBy: owner.userID,
		}); err != nil {
			t.Fatalf("create purchase: %v", err)
		}

		pMov := movementParams(owner, "purchase_in", "10")
		pMov.SourceID = &purchaseID
		pMov.BalanceAfter = numeric("10")
		if _, err := q.CreateMovement(ctx, pMov); err != nil {
			t.Fatalf("create purchase movement: %v", err)
		}

		adjMov := movementParams(owner, "adjustment_out", "-2")
		adjMov.BalanceAfter = numeric("8")
		if _, err := q.CreateMovement(ctx, adjMov); err != nil {
			t.Fatalf("create adjustment movement: %v", err)
		}

		rows, err := q.ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID: owner.tenantID, ProductID: owner.productID, RowLimit: 10, RowOffset: 0,
		})
		if err != nil {
			t.Fatalf("ListProductMovements: %v", err)
		}
		// Newest by seq first; the last two are from seedSale and seedStock.
		types := make([]string, len(rows))
		for i, row := range rows {
			types[i] = row.MovementType
		}
		if want := []string{"adjustment_out", "purchase_in", "sale_out", "initial_stock"}; !slices.Equal(types, want) {
			t.Fatalf("movements = %v, want %v", types, want)
		}
		if rows[1].PurchaseInvoiceNumber == nil || *rows[1].PurchaseInvoiceNumber != invNum {
			t.Fatalf("purchase invoice = %v, want %q", rows[1].PurchaseInvoiceNumber, invNum)
		}
		if rows[1].PurchaseSupplierName == nil || *rows[1].PurchaseSupplierName != "Distribuidora Norte" {
			t.Fatalf("purchase supplier = %v, want Distribuidora Norte", rows[1].PurchaseSupplierName)
		}

		// Filter by movement_type + summary.
		mt := "purchase_in"
		sumRow, err := q.SummarizeProductMovements(ctx, store.SummarizeProductMovementsParams{
			TenantID: owner.tenantID, ProductID: owner.productID, MovementType: &mt,
		})
		if err != nil || sumRow.Total != 1 {
			t.Fatalf("SummarizeProductMovements(purchase_in) = %+v, %v; want total=1", sumRow, err)
		}

		// Tenant B sees zero movements for tenant A's product.
		setTenant(ctx, t, tx, other.tenantID)
		otherRows, err := q.ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID: other.tenantID, ProductID: owner.productID, RowLimit: 10, RowOffset: 0,
		})
		if err != nil {
			t.Fatalf("tenant B ListProductMovements: %v", err)
		}
		if len(otherRows) != 0 {
			t.Fatalf("tenant B saw %d movements of tenant A", len(otherRows))
		}
	})
}
