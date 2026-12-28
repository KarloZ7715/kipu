package inventory

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// nanosPerCent converts quantity * cost (thousandths * millionths) to cents.
const nanosPerCent = QtyScale * CostScale / 100

var (
	// ErrBalanceNotFound is returned when a product never had stock at a
	// location, or in a lot there, so it has no cost to correct.
	ErrBalanceNotFound = errors.New("inventory: product has no stock balance there")
	// ErrCostChanged matches *CostChangedError with errors.Is.
	ErrCostChanged = errors.New("inventory: average cost changed")
)

// CostChangedError is returned when the average cost is no longer the one the
// caller expected, such as when a request that did succeed is repeated.
type CostChangedError struct {
	CurrentAvgCostMicros int64
}

func (e *CostChangedError) Error() string {
	return fmt.Sprintf("%v to %s", ErrCostChanged, formatScaledInt(e.CurrentAvgCostMicros, costExp))
}

func (e *CostChangedError) Unwrap() error { return ErrCostChanged }

// CostAdjustmentInput is a new average cost for the stock of one balance.
type CostAdjustmentInput struct {
	ProductID uuid.UUID
	// LocationID may be nil in a tenant with a single location.
	LocationID *uuid.UUID
	// BatchID is required for a lot-tracked product and nil for any other.
	BatchID           *uuid.UUID
	NewUnitCostMicros int64
	// ExpectedAvgCostMicros is the average cost the user saw and is correcting.
	ExpectedAvgCostMicros int64
	Reason                string
}

func (in CostAdjustmentInput) validate() (reason string, err error) {
	switch {
	case in.ProductID == uuid.Nil:
		return "", &ValidationError{Field: "product_id", Message: "must not be the nil UUID"}
	case in.LocationID != nil && *in.LocationID == uuid.Nil:
		return "", &ValidationError{Field: "location_id", Message: "must not be the nil UUID"}
	case in.BatchID != nil && *in.BatchID == uuid.Nil:
		return "", &ValidationError{Field: "batch_id", Message: "must not be the nil UUID"}
	case !validCost(in.NewUnitCostMicros):
		return "", &ValidationError{Field: "new_unit_cost", Message: "must be zero or more and in range"}
	case !validCost(in.ExpectedAvgCostMicros):
		return "", &ValidationError{Field: "expected_avg_cost", Message: "must be zero or more and in range"}
	}
	reason, problem := cleanReason(in.Reason)
	if problem != "" {
		return "", &ValidationError{Field: "reason", Message: problem}
	}
	return reason, nil
}

// CostAdjustmentResult is a recorded cost adjustment.
type CostAdjustmentResult struct {
	MovementID          uuid.UUID
	ProductID           uuid.UUID
	LocationID          uuid.UUID
	BatchID             *uuid.UUID
	QtyMilli            int64
	AvgCostBeforeMicros int64
	AvgCostAfterMicros  int64
	// ValueDeltaCents is how much the value of the stock on hand changed. It is 0
	// when there is none.
	ValueDeltaCents int64
	CreatedAt       time.Time
}

// AdjustCost replaces the average cost of a balance without changing its
// quantity, for an owner or admin (ErrForbidden). It also works without stock,
// because sales that take the balance below zero still use that cost.
//
// It returns *CostChangedError when the average cost is not the expected one,
// ErrBalanceNotFound when there is no balance, and ErrBatchRequired or
// ErrBatchNotAllowed when BatchID does not match how the product is tracked.
func AdjustCost(ctx context.Context, db database.Beginner, in CostAdjustmentInput) (CostAdjustmentResult, error) {
	principal, err := RequireCostManager(ctx)
	if err != nil {
		return CostAdjustmentResult{}, err
	}
	if in.Reason, err = in.validate(); err != nil {
		return CostAdjustmentResult{}, err
	}

	var result CostAdjustmentResult
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		result, err = adjustCost(ctx, tx, principal, in)
		return err
	})
	if err != nil {
		return CostAdjustmentResult{}, err
	}
	return result, nil
}

// adjustCost does the work of AdjustCost inside tx, for a valid input.
func adjustCost(ctx context.Context, tx pgx.Tx, principal auth.Principal, in CostAdjustmentInput) (CostAdjustmentResult, error) {
	l := ledger{q: store.New(tx), principal: principal, source: Source{Type: SourceAdjustment}}
	locationID, err := resolveLocation(ctx, l.q, principal.TenantID, in.LocationID)
	if err != nil {
		return CostAdjustmentResult{}, err
	}
	rules, err := lockProductRules(ctx, l.q, principal.TenantID, []uuid.UUID{in.ProductID})
	if err != nil {
		return CostAdjustmentResult{}, err
	}
	if err := checkBatchRule(rules[in.ProductID], l.source.Type, in.BatchID); err != nil {
		return CostAdjustmentResult{}, err
	}
	row, err := l.q.LockStockBalance(ctx, store.LockStockBalanceParams{
		TenantID: principal.TenantID, LocationID: locationID, ProductID: in.ProductID, BatchID: in.BatchID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CostAdjustmentResult{}, ErrBalanceNotFound
	}
	if err != nil {
		return CostAdjustmentResult{}, fmt.Errorf("inventory: lock stock balance: %w", err)
	}
	b, err := balanceFromStore(row)
	if err != nil {
		return CostAdjustmentResult{}, err
	}

	before := b.avgMicros
	if before != in.ExpectedAvgCostMicros {
		return CostAdjustmentResult{}, &CostChangedError{CurrentAvgCostMicros: before}
	}
	if before == in.NewUnitCostMicros {
		return CostAdjustmentResult{}, &ValidationError{Field: "new_unit_cost", Message: "must differ from current avg_cost"}
	}
	valueDelta := new(big.Int)
	if b.qtyMilli > 0 {
		valueDelta = divHalfUp(stockValue(b.qtyMilli, in.NewUnitCostMicros-before), big.NewInt(nanosPerCent))
		if valueDelta.CmpAbs(big.NewInt(MaxMoneyCents)) > 0 {
			return CostAdjustmentResult{}, &ValidationError{Field: "new_unit_cost", Message: "changes the stock value beyond the supported range"}
		}
	}

	movement, err := l.write(ctx, b, entry{typ: MovementCostAdjustment, reason: &in.Reason}, in.NewUnitCostMicros, in.NewUnitCostMicros)
	if err != nil {
		return CostAdjustmentResult{}, err
	}
	if err := l.save(ctx, b); err != nil {
		return CostAdjustmentResult{}, err
	}
	return CostAdjustmentResult{
		MovementID:          movement.ID,
		ProductID:           b.productID,
		LocationID:          b.locationID,
		BatchID:             b.batchID,
		QtyMilli:            b.qtyMilli,
		AvgCostBeforeMicros: before,
		AvgCostAfterMicros:  b.avgMicros,
		ValueDeltaCents:     valueDelta.Int64(),
		CreatedAt:           movement.CreatedAt,
	}, nil
}

// resolveLocation returns explicit, or the tenant's only location when nil.
func resolveLocation(ctx context.Context, q *store.Queries, tenantID uuid.UUID, explicit *uuid.UUID) (uuid.UUID, error) {
	if explicit != nil {
		return *explicit, nil
	}
	locations, err := q.ListLocations(ctx, tenantID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("inventory: list locations: %w", err)
	}
	if len(locations) != 1 {
		return uuid.Nil, &ValidationError{Field: "location_id", Message: "is required unless the business has exactly one location"}
	}
	return locations[0].ID, nil
}
