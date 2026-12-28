package inventory

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// dustMicros is how far the average cost of a balance may have drifted from
// rounding. Each movement rounds it by up to half a millionth, so this covers at
// least 20 of them. The drift in value scales with the most stock that was
// averaged, not with what is left, so it is multiplied by the peak balance.
const dustMicros = 10

// ErrReversalBlocked matches *ReversalBlockedError with errors.Is.
var ErrReversalBlocked = errors.New("inventory: purchase cannot be reversed")

// ReversalBlockerCode is why a purchase cannot be taken out of a balance.
type ReversalBlockerCode string

const (
	// BlockerInsufficientQuantity: less stock is left than was purchased.
	BlockerInsufficientQuantity ReversalBlockerCode = "insufficient_quantity"
	// BlockerNegativeValue: the stock left is worth less than the purchase.
	BlockerNegativeValue ReversalBlockerCode = "negative_value"
	// BlockerValueWithoutStock: no stock would be left to carry the rest of the
	// value.
	BlockerValueWithoutStock ReversalBlockerCode = "value_without_stock"
	// BlockerStockDepletedSince: the stock was at or below zero around or after
	// the purchase, which discards the value it had, so the purchase's share of the
	// current average is unknown.
	BlockerStockDepletedSince ReversalBlockerCode = "stock_depleted_since"
	// BlockerCostCorrectedSince: a later cost adjustment already replaced the
	// purchase's cost.
	BlockerCostCorrectedSince ReversalBlockerCode = "cost_corrected_since"
	// BlockerBatchExpired: expired stock only leaves through DisposeBatch.
	BlockerBatchExpired ReversalBlockerCode = "batch_expired"
	// BlockerCostOutOfRange: the value left is too high for the stock left to
	// carry as an average cost.
	BlockerCostOutOfRange ReversalBlockerCode = "cost_out_of_range"
)

// ReversalRemedy is what to do instead of a blocked reversal.
type ReversalRemedy string

const (
	// RemedyCostAdjustment is AdjustCost.
	RemedyCostAdjustment ReversalRemedy = "cost_adjustment"
	// RemedyDisposeBatch is DisposeBatch.
	RemedyDisposeBatch ReversalRemedy = "dispose_batch"
)

// reversalBlockers holds the remedy and message of each blocker.
var reversalBlockers = map[ReversalBlockerCode]struct {
	remedy  ReversalRemedy
	message string
}{
	BlockerInsufficientQuantity: {RemedyCostAdjustment, "part of the purchased stock is already gone"},
	BlockerNegativeValue:        {RemedyCostAdjustment, "the remaining stock is worth less than the purchase"},
	BlockerValueWithoutStock:    {RemedyCostAdjustment, "reversing would leave value without stock"},
	BlockerStockDepletedSince:   {RemedyCostAdjustment, "the stock ran out around or after the purchase, so its average cost no longer carries it"},
	BlockerCostCorrectedSince:   {RemedyCostAdjustment, "the average cost was corrected after the purchase"},
	BlockerCostOutOfRange:       {RemedyCostAdjustment, "the average cost of the remaining stock would be out of range"},
	BlockerBatchExpired:         {RemedyDisposeBatch, "the lot is expired and needs a supervisor's approval to leave"},
}

// ReversalBlocker is one reason why one balance blocks a reversal.
type ReversalBlocker struct {
	Code       ReversalBlockerCode
	Remedy     ReversalRemedy
	LocationID uuid.UUID
	ProductID  uuid.UUID
	BatchID    *uuid.UUID
	Message    string
}

// ReversalBlockedError is returned with every blocker when a purchase cannot be
// reversed.
type ReversalBlockedError struct {
	Blockers []ReversalBlocker
}

func (e *ReversalBlockedError) Error() string {
	return fmt.Sprintf("%v: %d blocker(s), first %s on product %s",
		ErrReversalBlocked, len(e.Blockers), e.Blockers[0].Code, e.Blockers[0].ProductID)
}

func (e *ReversalBlockedError) Unwrap() error { return ErrReversalBlocked }

// ReversalBalance is what a reversal does to one balance.
type ReversalBalance struct {
	LocationID   uuid.UUID
	LocationName string
	ProductID    uuid.UUID
	ProductName  string
	BaseUnit     string
	BatchID      *uuid.UUID
	// LotCode is set when BatchID is.
	LotCode             *string
	QtyBeforeMilli      int64
	AvgCostBeforeMicros int64
	QtyAfterMilli       int64
	// AvgCostAfterMicros is nil when the balance blocks the reversal.
	AvgCostAfterMicros *int64
}

// ReversalPlan is what reversing a purchase would do. It can only be reversed
// when there are no Blockers.
type ReversalPlan struct {
	Balances []ReversalBalance
	Blockers []ReversalBlocker
}

// reversalLine is one purchase_in movement to undo.
type reversalLine struct {
	qtyMilli   int64
	costMicros int64
}

// reversalTarget is a balance with every line of the purchase that went into it.
type reversalTarget struct {
	balance *balance
	lines   []reversalLine
	// The names are only shown in the plan.
	locationName, productName, baseUnit string
	lotCode                             *string
	// qtyBefore is the stock just before the first line.
	qtyBefore int64
	// restoreAvg is the cost to go back to, and restoreQty the stock it applied to:
	// just before the first line, or before the already reversed purchases that
	// directly precede it.
	restoreQty int64
	restoreAvg int64
	// peakQty is the most stock there was since the first line.
	peakQty int64
	// undisturbed means that only already reversed purchases moved the stock after
	// the last line.
	undisturbed bool
	// The rest is what happened after the first line.
	depletedSince      bool
	costCorrectedSince bool
	expired            bool
}

// plan returns the average cost after undoing each line, or what blocks it. The
// arithmetic is exact, in billionths of a currency unit.
func (r *reversalTarget) plan() (avgAfter []int64, blockers []ReversalBlockerCode) {
	if r.expired && r.balance.qtyMilli > 0 {
		blockers = append(blockers, BlockerBatchExpired)
	}
	// Stock received onto a negative balance only added value for the part above
	// zero, so subtracting its whole cost would be wrong too.
	if r.depletedSince || r.qtyBefore < 0 {
		blockers = append(blockers, BlockerStockDepletedSince)
	}
	if r.costCorrectedSince {
		blockers = append(blockers, BlockerCostCorrectedSince)
	}

	qty, value := r.balance.qtyMilli, stockValue(r.balance.qtyMilli, r.balance.avgMicros)
	dust := stockValue(max(qty, r.peakQty), dustMicros)
	qtyLeft, valueLeft := qty, new(big.Int).Set(value)
	for _, line := range r.lines {
		qtyLeft -= line.qtyMilli
		valueLeft.Sub(valueLeft, stockValue(line.qtyMilli, line.costMicros))
	}
	// The balance returns to a known earlier state, so its cost is restored instead
	// of computed from a rounded average. The quantities differ when a purchase from
	// before a sale was reversed after this one was received: restoreAvg still
	// includes that purchase.
	intact := r.undisturbed && qtyLeft == r.restoreQty

	var avgLeft int64
	switch {
	case qtyLeft < 0:
		blockers = append(blockers, BlockerInsufficientQuantity)
	case intact:
		avgLeft = r.restoreAvg
	case valueLeft.Cmp(new(big.Int).Neg(dust)) < 0:
		blockers = append(blockers, BlockerNegativeValue)
	case qtyLeft == 0 && valueLeft.Cmp(dust) > 0:
		blockers = append(blockers, BlockerValueWithoutStock)
	case qtyLeft == 0:
		avgLeft = r.restoreAvg
	case valueLeft.Sign() > 0:
		var err error
		if avgLeft, err = roundHalfUpDiv(valueLeft, big.NewInt(qtyLeft)); err != nil {
			blockers = append(blockers, BlockerCostOutOfRange)
		}
	}
	if len(blockers) > 0 {
		return nil, blockers
	}

	avgAfter = make([]int64, len(r.lines))
	last := len(r.lines) - 1
	for i, line := range r.lines[:last] {
		qty -= line.qtyMilli
		value.Sub(value, stockValue(line.qtyMilli, line.costMicros))
		if value.Sign() <= 0 {
			continue
		}
		var err error
		if avgAfter[i], err = roundHalfUpDiv(value, big.NewInt(qty)); err != nil {
			// Only the kardex shows this step: the last line sets the final cost.
			avgAfter[i] = maxCostMicros
		}
	}
	avgAfter[last] = avgLeft
	return avgAfter, nil
}

// loadReversalTargets reads the lines of a purchase, grouped by balance in
// movement order.
func loadReversalTargets(ctx context.Context, q *store.Queries, tenantID, purchaseID uuid.UUID) ([]*reversalTarget, error) {
	rows, err := q.ListPurchaseReversalLines(ctx, store.ListPurchaseReversalLinesParams{TenantID: tenantID, PurchaseID: purchaseID})
	if err != nil {
		return nil, fmt.Errorf("inventory: list purchase movements: %w", err)
	}
	var targets []*reversalTarget
	byBalance := make(map[uuid.UUID]*reversalTarget)
	for _, row := range rows {
		var line reversalLine
		if line.qtyMilli, err = fromNumeric(row.QuantityDelta, qtyExp); err != nil {
			return nil, fmt.Errorf("inventory: read purchased quantity: %w", err)
		}
		if line.costMicros, err = fromNumeric(row.UnitCost, costExp); err != nil {
			return nil, fmt.Errorf("inventory: read purchased cost: %w", err)
		}

		target, ok := byBalance[row.BalanceID]
		if !ok {
			// Rows are oldest first, so BalanceBefore is from before the first line.
			target = &reversalTarget{
				balance:            &balance{id: row.BalanceID, locationID: row.LocationID, productID: row.ProductID, batchID: row.BatchID},
				undisturbed:        !row.HasLaterActiveMovements,
				depletedSince:      row.HasLaterDepletion,
				costCorrectedSince: row.HasLaterCostAdjustment,
				expired:            row.IsExpired,
				locationName:       row.LocationName,
				productName:        row.ProductName,
				baseUnit:           row.BaseUnit,
				lotCode:            row.LotCode,
			}
			if err := target.balance.setAmounts(row.BalanceQuantity, row.BalanceAvgCost); err != nil {
				return nil, err
			}
			if target.qtyBefore, err = fromNumeric(row.BalanceBefore, qtyExp); err != nil {
				return nil, fmt.Errorf("inventory: read balance before purchase: %w", err)
			}
			if target.restoreQty, err = fromNumeric(row.RestoreQuantity, qtyExp); err != nil {
				return nil, fmt.Errorf("inventory: read balance to restore: %w", err)
			}
			if target.restoreAvg, err = fromNumeric(row.RestoreAvgCost, costExp); err != nil {
				return nil, fmt.Errorf("inventory: read average cost to restore: %w", err)
			}
			if target.peakQty, err = fromNumeric(row.PeakBalance, qtyExp); err != nil {
				return nil, fmt.Errorf("inventory: read peak balance: %w", err)
			}
			byBalance[row.BalanceID] = target
			targets = append(targets, target)
		}
		target.lines = append(target.lines, line)
	}
	return targets, nil
}

// planReversal plans every target, so all blockers are found at once. avgAfter is
// indexed like targets.
func planReversal(targets []*reversalTarget) (plan ReversalPlan, avgAfter [][]int64) {
	avgAfter = make([][]int64, len(targets))
	for i, target := range targets {
		b := target.balance
		var codes []ReversalBlockerCode
		avgAfter[i], codes = target.plan()
		for _, code := range codes {
			info := reversalBlockers[code]
			plan.Blockers = append(plan.Blockers, ReversalBlocker{
				Code: code, Remedy: info.remedy, Message: info.message,
				LocationID: b.locationID, ProductID: b.productID, BatchID: b.batchID,
			})
		}
		after := ReversalBalance{
			LocationID: b.locationID, ProductID: b.productID, BatchID: b.batchID,
			LocationName: target.locationName, ProductName: target.productName,
			BaseUnit: target.baseUnit, LotCode: target.lotCode,
			QtyBeforeMilli: b.qtyMilli, AvgCostBeforeMicros: b.avgMicros, QtyAfterMilli: b.qtyMilli,
		}
		for _, line := range target.lines {
			after.QtyAfterMilli -= line.qtyMilli
		}
		if len(codes) == 0 {
			after.AvgCostAfterMicros = &avgAfter[i][len(target.lines)-1]
		}
		plan.Balances = append(plan.Balances, after)
	}
	return plan, avgAfter
}

// PlanPurchaseReversal returns what ReversePurchase would do right now, for an
// owner or admin (ErrForbidden). It locks nothing, so later movements can change
// the answer. tx must come from database.WithTenant for the principal's tenant.
func PlanPurchaseReversal(ctx context.Context, tx pgx.Tx, purchaseID uuid.UUID) (ReversalPlan, error) {
	principal, err := RequireCostManager(ctx)
	if err != nil {
		return ReversalPlan{}, err
	}
	targets, err := loadReversalTargets(ctx, store.New(tx), principal.TenantID, purchaseID)
	if err != nil {
		return ReversalPlan{}, err
	}
	plan, _ := planReversal(targets)
	return plan, nil
}

// ReversePurchase takes the units of a purchase back out at their original cost,
// for an owner or admin (ErrForbidden). Sales in between keep the cost they were
// recorded with, so the value of the stock left plus the recorded cost of sales
// stays equal to what the other movements put in, up to rounding. The average cost
// is therefore not always what it would have been without the purchase, but
// when nothing else moved the stock since, the previous one is restored exactly.
// It returns *ReversalBlockedError when some balance cannot give the purchase
// back, even if the product allows negative stock.
//
// reversalID is the purchase_reversals row, which the caller must insert in tx
// before this call: its unique key makes a concurrent second reversal wait
// without holding stock locks. ErrInvalidMovement means that the row is not of
// this purchase or that its stock was already taken out. tx must come from database.WithTenant for the
// principal's tenant, and must be rolled back on any error.
func ReversePurchase(ctx context.Context, tx pgx.Tx, purchaseID, reversalID uuid.UUID, reason string) error {
	principal, err := RequireCostManager(ctx)
	if err != nil {
		return err
	}
	source := Source{Type: SourcePurchaseReversal, ID: &reversalID}
	if err := source.validate(); err != nil {
		return err
	}
	reason, problem := cleanReason(reason)
	if problem != "" {
		return &ValidationError{Field: "reason", Message: problem}
	}

	l := ledger{q: store.New(tx), principal: principal, source: source}
	productIDs, err := l.q.ListPurchaseProductIDs(ctx, store.ListPurchaseProductIDsParams{TenantID: principal.TenantID, PurchaseID: purchaseID})
	if err != nil {
		return fmt.Errorf("inventory: list purchased products: %w", err)
	}
	if _, err := lockProductRules(ctx, l.q, principal.TenantID, productIDs); err != nil {
		return err
	}
	if err := l.q.LockPurchaseBalances(ctx, store.LockPurchaseBalancesParams{TenantID: principal.TenantID, PurchaseID: purchaseID}); err != nil {
		return fmt.Errorf("inventory: lock purchased stock: %w", err)
	}
	// New statements, so they see every movement committed before the locks.
	check, err := l.q.CheckPurchaseReversal(ctx, store.CheckPurchaseReversalParams{
		TenantID: principal.TenantID, ReversalID: reversalID, PurchaseID: purchaseID,
	})
	switch {
	case err != nil:
		return fmt.Errorf("inventory: check purchase reversal: %w", err)
	case !check.BelongsToPurchase:
		return fmt.Errorf("%w: reversal %s is not of purchase %s", ErrInvalidMovement, reversalID, purchaseID)
	case check.AlreadyApplied:
		return fmt.Errorf("%w: reversal %s was already applied", ErrInvalidMovement, reversalID)
	}
	targets, err := loadReversalTargets(ctx, l.q, principal.TenantID, purchaseID)
	if err != nil {
		return err
	}
	plan, avgAfter := planReversal(targets)
	if len(plan.Blockers) > 0 {
		return &ReversalBlockedError{Blockers: plan.Blockers}
	}

	for i, target := range targets {
		for j, line := range target.lines {
			e := entry{typ: MovementPurchaseReversal, qtyMilli: -line.qtyMilli, reason: &reason}
			if _, err := l.write(ctx, target.balance, e, line.costMicros, avgAfter[i][j]); err != nil {
				return err
			}
		}
		if err := l.save(ctx, target.balance); err != nil {
			return err
		}
	}
	return nil
}
