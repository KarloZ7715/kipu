package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// ledger writes movements of one source together with the balances they change.
// Callers lock products first, then balances in compareKeys order.
type ledger struct {
	q         *store.Queries
	principal auth.Principal
	source    Source
}

// balance is a locked stock_balances row. record changes it in memory and save
// writes it back.
type balance struct {
	id         uuid.UUID
	locationID uuid.UUID
	productID  uuid.UUID
	batchID    *uuid.UUID
	qtyMilli   int64
	avgMicros  int64

	allowNegative bool
}

// entry is one movement to record on a balance.
type entry struct {
	// id is generated when nil.
	id       *uuid.UUID
	typ      MovementType
	qtyMilli int64
	// unitCostMicros is averaged into the balance. When nil, the movement takes
	// the balance's average cost and leaves it unchanged.
	unitCostMicros *int64
	reason         *string
	reasonCode     *string
	authorizedBy   *uuid.UUID
}

func (l ledger) ensureAndLock(ctx context.Context, locationID, productID uuid.UUID, batchID *uuid.UUID) (*balance, error) {
	key := store.LockStockBalanceParams{
		TenantID: l.principal.TenantID, LocationID: locationID, ProductID: productID, BatchID: batchID,
	}
	if err := l.q.EnsureStockBalance(ctx, store.EnsureStockBalanceParams(key)); err != nil {
		if violatesBatchKey(err) {
			return nil, fmt.Errorf("%w: %s", ErrBatchNotFound, batchID)
		}
		return nil, fmt.Errorf("inventory: ensure stock balance: %w", err)
	}
	row, err := l.q.LockStockBalance(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("inventory: lock stock balance: %w", err)
	}
	return balanceFromStore(row)
}

func balanceFromStore(row store.StockBalance) (*balance, error) {
	b := &balance{id: row.ID, locationID: row.LocationID, productID: row.ProductID, batchID: row.BatchID}
	return b, b.setAmounts(row.Quantity, row.AvgCost)
}

func (b *balance) setAmounts(quantity, avgCost pgtype.Numeric) error {
	var err error
	if b.qtyMilli, err = fromNumeric(quantity, qtyExp); err != nil {
		return fmt.Errorf("inventory: read stock balance %s: %w", b.id, err)
	}
	if b.avgMicros, err = fromNumeric(avgCost, costExp); err != nil {
		return fmt.Errorf("inventory: read stock avg_cost %s: %w", b.id, err)
	}
	return nil
}

// record checks e against b, works out its costs, and writes it.
func (l ledger) record(ctx context.Context, b *balance, e entry) (store.InventoryMovement, error) {
	next := b.qtyMilli + e.qtyMilli
	if next > maxQtyMilli || next < -maxQtyMilli {
		return store.InventoryMovement{}, fmt.Errorf("%w: resulting balance out of range", ErrInvalidMovement)
	}
	if e.qtyMilli < 0 && next < 0 && !b.allowNegative {
		return store.InventoryMovement{}, &InsufficientStockError{
			LocationID:     b.locationID,
			ProductID:      b.productID,
			BatchID:        b.batchID,
			AvailableMilli: b.qtyMilli,
			RequestedMilli: -e.qtyMilli,
		}
	}

	unitCost, avg := b.avgMicros, b.avgMicros
	if e.unitCostMicros != nil {
		var err error
		unitCost = *e.unitCostMicros
		if avg, err = movingAverageCost(b.qtyMilli, b.avgMicros, e.qtyMilli, unitCost); err != nil {
			return store.InventoryMovement{}, fmt.Errorf("inventory: moving average cost: %w", err)
		}
	}
	return l.write(ctx, b, e, unitCost, avg)
}

// write records e at unitCost, leaving b at avg. It ignores e.unitCostMicros.
func (l ledger) write(ctx context.Context, b *balance, e entry, unitCost, avg int64) (store.InventoryMovement, error) {
	next := b.qtyMilli + e.qtyMilli
	sourceType := string(l.source.Type)
	row, err := l.q.CreateMovement(ctx, store.CreateMovementParams{
		TenantID:      l.principal.TenantID,
		ID:            e.id,
		LocationID:    b.locationID,
		ProductID:     b.productID,
		BatchID:       b.batchID,
		MovementType:  string(e.typ),
		QuantityDelta: toNumeric(e.qtyMilli, qtyExp),
		UnitCost:      toNumeric(unitCost, costExp),
		CreatedBy:     l.principal.UserID,
		AuthorizedBy:  e.authorizedBy,
		SourceType:    &sourceType,
		SourceID:      l.source.ID,
		Reason:        e.reason,
		ReasonCode:    e.reasonCode,
		BalanceAfter:  toNumeric(next, qtyExp),
		AvgCostBefore: toNumeric(b.avgMicros, costExp),
		AvgCostAfter:  toNumeric(avg, costExp),
	})
	if err != nil {
		if violates(err, "inventory_movements_expired_batch_blocked") {
			return store.InventoryMovement{}, fmt.Errorf("%w: %s", ErrBatchExpired, b.batchID)
		}
		if violatesBatchKey(err) {
			return store.InventoryMovement{}, fmt.Errorf("%w: %s", ErrBatchNotFound, b.batchID)
		}
		return store.InventoryMovement{}, fmt.Errorf("inventory: create movement: %w", err)
	}
	b.qtyMilli, b.avgMicros = next, avg
	return row, nil
}

func (l ledger) save(ctx context.Context, b *balance) error {
	if _, err := l.q.UpdateStockBalance(ctx, store.UpdateStockBalanceParams{
		Quantity: toNumeric(b.qtyMilli, qtyExp),
		AvgCost:  toNumeric(b.avgMicros, costExp),
		TenantID: l.principal.TenantID,
		ID:       b.id,
	}); err != nil {
		return fmt.Errorf("inventory: update stock balance: %w", err)
	}
	return nil
}

// violatesBatchKey reports whether err means that a lot does not exist for the
// tenant and product of the row that names it.
func violatesBatchKey(err error) bool {
	return violates(err, "stock_balances_batch_fkey") || violates(err, "inventory_movements_batch_fkey")
}

// violates reports whether err breaks the named database constraint.
func violates(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.ConstraintName == constraint
}
