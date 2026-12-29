package inventory

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// ReturnedStock is stock of a sale that its customer brought back.
type ReturnedStock struct {
	LocationID uuid.UUID
	ProductID  uuid.UUID
	// BatchID is the lot it was sold from, nil without lots.
	BatchID *uuid.UUID
	// QtyMilli is positive, in thousandths of the product's base unit.
	QtyMilli int64
	// UnitCostMicros is the cost it was sold at.
	UnitCostMicros int64
	// Writeoff keeps it out of the stock for sale, because it is damaged or its
	// lot expired.
	Writeoff bool
}

// ReturnedMovements are the kardex movements of one ReturnedStock.
type ReturnedMovements struct {
	InID uuid.UUID
	// WriteoffID is nil unless the stock was written off.
	WriteoffID *uuid.UUID
}

// ReturnStock records in tx the stock that came back in the sale return
// returnID, which the caller commits with it. Stock for sale enters at the cost
// it was sold at, averaged into the balance. Stock to write off enters and
// leaves at that same cost, so it does not change the balance.
//
// Stock of an expired lot can only be written off (ErrBatchExpired). A product
// that started or stopped being tracked by lot after the sale fails with
// ErrBatchRequired or ErrBatchNotAllowed. authorizedBy is the owner or admin
// behind the return.
//
// The result is in the order of items. tx must come from database.WithTenant
// for the principal's tenant.
func ReturnStock(ctx context.Context, tx pgx.Tx, returnID uuid.UUID, reason string, authorizedBy uuid.UUID, items []ReturnedStock) ([]ReturnedMovements, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	source := Source{Type: SourceSaleReturn, ID: &returnID}
	if err := source.validate(); err != nil {
		return nil, err
	}
	reason, problem := cleanReason(reason)
	if problem != "" {
		return nil, fmt.Errorf("%w: reason %s", ErrInvalidMovement, problem)
	}

	keys := make([]Movement, len(items))
	productIDs := make([]uuid.UUID, len(items))
	for i, item := range items {
		keys[i] = Movement{
			LocationID: item.LocationID, ProductID: item.ProductID, BatchID: item.BatchID,
			Type: MovementReturnIn, QtyMilli: item.QtyMilli, UnitCostMicros: &item.UnitCostMicros,
		}
		if _, err := keys[i].validate(); err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		productIDs[i] = item.ProductID
	}

	l := ledger{q: store.New(tx), principal: principal, source: source}
	rules, err := lockProductRules(ctx, l.q, principal.TenantID, productIDs)
	if err != nil {
		return nil, err
	}

	result := make([]ReturnedMovements, len(items))
	order := lockOrder(keys)
	for start := 0; start < len(order); {
		first := keys[order[start]]
		if err := checkBatchRule(rules[first.ProductID], source.Type, first.BatchID); err != nil {
			return nil, err
		}
		expired := false
		if first.BatchID != nil {
			batch, err := l.q.GetInventoryBatch(ctx, store.GetInventoryBatchParams{TenantID: principal.TenantID, ID: *first.BatchID})
			if err != nil {
				return nil, fmt.Errorf("inventory: get lot: %w", err)
			}
			expired = batch.IsExpired
		}
		b, err := l.ensureAndLock(ctx, first.LocationID, first.ProductID, first.BatchID)
		if err != nil {
			return nil, err
		}

		end := start + 1
		for end < len(order) && compareKeys(first, keys[order[end]]) == 0 {
			end++
		}
		for _, i := range order[start:end] {
			if expired && !items[i].Writeoff {
				return nil, fmt.Errorf("%w: %s", ErrBatchExpired, first.BatchID)
			}
			if result[i], err = l.takeBack(ctx, b, items[i], expired, reason, authorizedBy); err != nil {
				return nil, err
			}
		}
		if err := l.save(ctx, b); err != nil {
			return nil, err
		}
		start = end
	}
	return result, nil
}

func (l ledger) takeBack(ctx context.Context, b *balance, item ReturnedStock, expired bool, reason string, authorizedBy uuid.UUID) (ReturnedMovements, error) {
	in := entry{
		typ: MovementReturnIn, qtyMilli: item.QtyMilli, unitCostMicros: &item.UnitCostMicros,
		reason: &reason, authorizedBy: &authorizedBy,
	}
	if !item.Writeoff {
		movement, err := l.record(ctx, b, in)
		return ReturnedMovements{InID: movement.ID}, err
	}

	if b.qtyMilli > maxQtyMilli-item.QtyMilli {
		return ReturnedMovements{}, fmt.Errorf("%w: resulting balance out of range", ErrInvalidMovement)
	}
	avg := b.avgMicros
	entered, err := l.write(ctx, b, in, item.UnitCostMicros, avg)
	if err != nil {
		return ReturnedMovements{}, err
	}
	code := ReasonDamage
	if expired {
		code = ReasonExpired
	}
	out := entry{
		typ: MovementWriteoff, qtyMilli: -item.QtyMilli,
		reason: &reason, reasonCode: ptrTo(string(code)), authorizedBy: &authorizedBy,
	}
	left, err := l.write(ctx, b, out, item.UnitCostMicros, avg)
	if err != nil {
		return ReturnedMovements{}, err
	}
	return ReturnedMovements{InID: entered.ID, WriteoffID: &left.ID}, nil
}
