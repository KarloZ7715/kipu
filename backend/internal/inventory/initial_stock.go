package inventory

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// InitialStockItem is one opening-stock or opening-cost entry for a newly
// created product at a location.
//
// When QtyMilli > 0, ApplyInitialStock writes an initial_stock movement and
// folds (QtyMilli, UnitCostMicros) into the product's opening balance and
// weighted average cost.
//
// When QtyMilli == 0 and UnitCostMicros > 0, no movement is written (the
// kardex requires positive inbound quantities), and a zero-quantity balance is
// created with avg_cost = UnitCostMicros so later negative-stock sales still
// have a cost basis.
type InitialStockItem struct {
	LocationID     uuid.UUID
	ProductID      uuid.UUID
	BatchID        *uuid.UUID
	QtyMilli       int64
	UnitCostMicros int64
}

func (item InitialStockItem) validate() error {
	switch {
	case item.LocationID == uuid.Nil || item.ProductID == uuid.Nil:
		return fmt.Errorf("%w: location and product are required", ErrInvalidMovement)
	case item.BatchID != nil && *item.BatchID == uuid.Nil:
		return fmt.Errorf("%w: batch_id must be nil or non-zero", ErrInvalidMovement)
	case item.QtyMilli < 0 || item.QtyMilli > maxQtyMilli:
		return fmt.Errorf("%w: initial stock quantity out of range", ErrInvalidMovement)
	case item.UnitCostMicros < 0 || item.UnitCostMicros > maxCostMicros:
		return fmt.Errorf("%w: initial unit cost out of range", ErrInvalidMovement)
	case item.QtyMilli == 0 && item.UnitCostMicros == 0:
		return fmt.Errorf("%w: initial stock item must have positive quantity or positive unit cost", ErrInvalidMovement)
	}
	return nil
}

type initialBalanceKey struct {
	locationID uuid.UUID
	productID  uuid.UUID
	batchID    uuid.UUID // uuid.Nil when no batch (validate rejects non-nil uuid.Nil)
}

type initialBalanceAcc struct {
	locationID     uuid.UUID
	productID      uuid.UUID
	batchID        *uuid.UUID
	totalQtyMilli  int64
	totalValueNano *big.Int // sum(QtyMilli * UnitCostMicros), scale 10^-9 currency
	zeroQtyCost    int64
}

// NewBatch is a lot of a product created in the same transaction.
type NewBatch struct {
	ProductID uuid.UUID
	LotCode   string
	ExpiresOn time.Time
}

// CreateInitialBatches creates lots of products that the same transaction
// created, in one round trip, and returns their IDs in order. Lots must not
// repeat. Use GetOrCreateBatch for products that may already have lots.
func CreateInitialBatches(ctx context.Context, tx pgx.Tx, batches []NewBatch) ([]uuid.UUID, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if len(batches) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(batches))
	params := make([]store.BatchCreateInventoryBatchesParams, len(batches))
	for i, b := range batches {
		code, err := NormalizeLotCode(b.LotCode)
		if err != nil {
			return nil, err
		}
		if err := ValidateExpiresOn(b.ExpiresOn); err != nil {
			return nil, err
		}
		ids[i] = uuid.New()
		params[i] = store.BatchCreateInventoryBatchesParams{
			TenantID:  principal.TenantID,
			ID:        ids[i],
			ProductID: b.ProductID,
			LotCode:   code,
			ExpiresOn: pgtype.Date{Time: calendarDay(b.ExpiresOn), Valid: true},
			CreatedBy: principal.UserID,
		}
	}
	if err := execBatch("lot", store.New(tx).BatchCreateInventoryBatches(ctx, params)); err != nil {
		return nil, err
	}
	return ids, nil
}

// ApplyInitialStock records opening initial_stock kardex movements and creates
// the corresponding stock_balances rows with their initial quantity and
// weighted average cost inside tx.
//
// Lots follow the same rules as in ApplyMovements. tx must come from database.WithTenant for the principal's tenant, and the
// caller commits or rolls it back together with the newly created products.
// Because stock_balances are inserted without ON CONFLICT, calling this for a
// (location, product, batch) that already has a balance fails loudly.
func ApplyInitialStock(ctx context.Context, tx pgx.Tx, source Source, items []InitialStockItem) error {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return err
	}
	if err := source.validate(); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}

	productIDs := make([]uuid.UUID, len(items))
	for i, item := range items {
		if err := item.validate(); err != nil {
			return fmt.Errorf("initial stock item %d: %w", i, err)
		}
		productIDs[i] = item.ProductID
	}
	q := store.New(tx)
	rules, err := lockProductRules(ctx, q, principal.TenantID, productIDs)
	if err != nil {
		return err
	}

	sourceType := string(source.Type)
	movParams := make([]store.BatchCreateMovementsParams, 0, len(items))
	accOrder := make([]initialBalanceKey, 0, len(items))
	accByKey := make(map[initialBalanceKey]*initialBalanceAcc, len(items))

	for i, item := range items {
		if err := checkBatchRule(rules[item.ProductID], source.Type, item.BatchID); err != nil {
			return fmt.Errorf("initial stock item %d: %w", i, err)
		}

		key := initialBalanceKey{
			locationID: item.LocationID,
			productID:  item.ProductID,
		}
		if item.BatchID != nil {
			key.batchID = *item.BatchID
		}

		acc, exists := accByKey[key]
		if !exists {
			acc = &initialBalanceAcc{
				locationID:     item.LocationID,
				productID:      item.ProductID,
				batchID:        item.BatchID,
				totalValueNano: new(big.Int),
			}
			accByKey[key] = acc
			accOrder = append(accOrder, key)
		}

		if item.QtyMilli > 0 {
			nextQty := acc.totalQtyMilli + item.QtyMilli
			if nextQty > maxQtyMilli {
				return fmt.Errorf("initial stock item %d: %w: resulting balance out of range", i, ErrInvalidMovement)
			}
			acc.totalQtyMilli = nextQty

			term := new(big.Int).Mul(big.NewInt(item.QtyMilli), big.NewInt(item.UnitCostMicros))
			acc.totalValueNano.Add(acc.totalValueNano, term)

			runningAvg, err := roundHalfUpDiv(acc.totalValueNano, big.NewInt(acc.totalQtyMilli))
			if err != nil {
				return fmt.Errorf("inventory: average cost for product %s: %w", acc.productID, err)
			}

			movParams = append(movParams, store.BatchCreateMovementsParams{
				TenantID:      principal.TenantID,
				LocationID:    item.LocationID,
				ProductID:     item.ProductID,
				BatchID:       item.BatchID,
				MovementType:  string(MovementInitialStock),
				QuantityDelta: toNumeric(item.QtyMilli, qtyExp),
				UnitCost:      toNumeric(item.UnitCostMicros, costExp),
				CreatedBy:     principal.UserID,
				SourceType:    &sourceType,
				SourceID:      source.ID,
				Reason:        nil,
				BalanceAfter:  toNumeric(acc.totalQtyMilli, qtyExp),
				AvgCostAfter:  toNumeric(runningAvg, costExp),
			})
		} else {
			acc.zeroQtyCost = item.UnitCostMicros
		}
	}

	balParams := make([]store.BatchCreateStockBalancesParams, 0, len(accOrder))
	for _, key := range accOrder {
		acc := accByKey[key]
		avgCostMicros := acc.zeroQtyCost
		if acc.totalQtyMilli > 0 {
			avg, err := roundHalfUpDiv(acc.totalValueNano, big.NewInt(acc.totalQtyMilli))
			if err != nil {
				return fmt.Errorf("inventory: average cost for product %s: %w", acc.productID, err)
			}
			avgCostMicros = avg
		}

		balParams = append(balParams, store.BatchCreateStockBalancesParams{
			TenantID:   principal.TenantID,
			LocationID: acc.locationID,
			ProductID:  acc.productID,
			BatchID:    acc.batchID,
			Quantity:   toNumeric(acc.totalQtyMilli, qtyExp),
			AvgCost:    toNumeric(avgCostMicros, costExp),
		})
	}

	if len(movParams) > 0 {
		if err := execBatch("movement", q.BatchCreateMovements(ctx, movParams)); err != nil {
			return err
		}
	}
	return execBatch("stock balance", q.BatchCreateStockBalances(ctx, balParams))
}

type batchExecer interface {
	Exec(func(int, error))
	Close() error
}

func execBatch(what string, br batchExecer) error {
	var firstErr error
	br.Exec(func(i int, err error) {
		if err == nil || firstErr != nil {
			return
		}
		if violatesBatchKey(err) {
			firstErr = fmt.Errorf("%w: %s %d", ErrBatchNotFound, what, i)
		} else {
			firstErr = fmt.Errorf("inventory: batch create %s %d: %w", what, i, err)
		}
	})
	if closeErr := br.Close(); firstErr == nil && closeErr != nil {
		return fmt.Errorf("inventory: close %s batch: %w", what, closeErr)
	}
	return firstErr
}
