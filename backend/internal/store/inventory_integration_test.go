package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// movementParams returns a movement of owner's product at owner's main
// location, without a lot, at a unit cost of 1250.5.
func movementParams(owner seededUser, movementType, delta string) store.CreateMovementParams {
	return store.CreateMovementParams{
		TenantID:      owner.tenantID,
		LocationID:    owner.locationID,
		ProductID:     owner.productID,
		MovementType:  movementType,
		QuantityDelta: numeric(delta),
		UnitCost:      numeric("1250.5"),
		CreatedBy:     owner.userID,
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

// seedStock adds one initial_stock movement and its unbatched balance to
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
		{name: "update", sql: "UPDATE inventory_movements SET quantity_delta = 99 WHERE tenant_id = $1"},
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

func TestStockBalanceIsUniquePerLocationProductAndBatch(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedInventoryOwner(ctx, t, tx, "balance")
		q := store.New(tx)
		batch := uuid.New()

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
		batch := uuid.New()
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
		batch := uuid.New()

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
