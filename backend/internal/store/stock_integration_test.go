package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const pgCheckViolationCode = "23514"

func stockCountParams(owner seededUser) store.CreateStockCountParams {
	return store.CreateStockCountParams{
		TenantID: owner.tenantID, ID: uuid.New(), LocationID: owner.locationID, ProductID: owner.productID,
		SystemQuantity: numeric("10"), CountedQuantity: numeric("9"), CreatedBy: owner.userID,
	}
}

func seedStockCount(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	if _, err := store.New(tx).CreateStockCount(ctx, stockCountParams(owner)); err != nil {
		t.Fatalf("create stock count: %v", err)
	}
	return owner
}

func TestStockCountsAreAppendOnly(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"UPDATE stock_counts SET counted_quantity = 1 WHERE tenant_id = $1",
		"DELETE FROM stock_counts WHERE tenant_id = $1",
	} {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedStockCount(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "counts"))
			_, err := tx.Exec(ctx, sql, owner.tenantID)
			requirePgError(t, err, pgInsufficientAccess)
		})
	}
}

func TestMovementReasonCodeAndCountRules(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedStock(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "reason-codes"))
		countID := uuid.New()

		movement := func(typ, delta, code string, change func(*store.CreateMovementParams)) store.CreateMovementParams {
			p := movementParams(owner, typ, delta)
			p.Reason = nil
			if code != "" {
				p.ReasonCode = &code
			}
			if change != nil {
				change(&p)
			}
			return p
		}
		note := func(p *store.CreateMovementParams) { text := "note"; p.Reason = &text }
		lot := func(p *store.CreateMovementParams) { p.BatchID = &owner.batchID }
		counted := func(p *store.CreateMovementParams) {
			source := "count"
			p.SourceType, p.SourceID = &source, &countID
		}

		allowed := []store.CreateMovementParams{
			movement("writeoff", "-1", "damage", nil),
			movement("writeoff", "-1", "expired", lot),
			movement("adjustment_out", "-1", "other", note),
			movement("adjustment_out", "-1", "count_error", counted),
		}
		for i, p := range allowed {
			if _, err := store.New(tx).CreateMovement(ctx, p); err != nil {
				t.Fatalf("movement %d: %v", i, err)
			}
		}

		refused := map[string]store.CreateMovementParams{
			"damage on an adjustment": movement("adjustment_out", "-1", "damage", nil),
			"expired without a lot":   movement("writeoff", "-1", "expired", nil),
			"other without a note":    movement("adjustment_in", "1", "other", nil),
			"other on a writeoff":     movement("writeoff", "-1", "other", note),
			"unknown code":            movement("writeoff", "-1", "gift", nil),
			"nothing explains it":     movement("adjustment_in", "1", "", nil),
			"count without its code":  movement("adjustment_in", "1", "", func(p *store.CreateMovementParams) { note(p); counted(p) }),
			"count without an id": movement("adjustment_in", "1", "count_error", func(p *store.CreateMovementParams) {
				counted(p)
				p.SourceID = nil
			}),
			"cost adjustment without text": movement("cost_adjustment", "0", "", nil),
		}
		for name, p := range refused {
			t.Run(name, func(t *testing.T) {
				expectPgErrorInSavepoint(ctx, t, tx, pgCheckViolationCode, func(sp pgx.Tx) error {
					_, err := store.New(sp).CreateMovement(ctx, p)
					return err
				})
			})
		}

		// A count applies its difference once.
		expectPgErrorInSavepoint(ctx, t, tx, "23505", func(sp pgx.Tx) error {
			_, err := store.New(sp).CreateMovement(ctx, movement("adjustment_out", "-1", "count_error", counted))
			return err
		})
	})
}
