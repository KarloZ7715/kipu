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
// least 20 of them.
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
	LocationID          uuid.UUID
	ProductID           uuid.UUID
	BatchID             *uuid.UUID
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
	// qtyBefore and avgBefore are the balance just before the first line.
	qtyBefore int64
	avgBefore int64
	// The rest is what happened after the first line.
	depletedSince      bool
	costCorrectedSince bool
	expired            bool
}

// plan returns the average cost after undoing each line, or what blocks it. The
// arithmetic is exact, in billionths of a currency unit.
func (r *reversalTarget) plan() (avgAfter []int64, blockers []ReversalBlockerCode, err error) {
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
	dust := stockValue(qty, dustMicros)
	qtyLeft, valueLeft := qty, new(big.Int).Set(value)
	for _, line := range r.lines {
		qtyLeft -= line.qtyMilli
		valueLeft.Sub(valueLeft, stockValue(line.qtyMilli, line.costMicros))
	}
	switch {
	case qtyLeft < 0:
		blockers = append(blockers, BlockerInsufficientQuantity)
	case valueLeft.Cmp(new(big.Int).Neg(dust)) < 0:
		blockers = append(blockers, BlockerNegativeValue)
	case qtyLeft == 0 && valueLeft.Cmp(dust) > 0:
		blockers = append(blockers, BlockerValueWithoutStock)
	}
	if len(blockers) > 0 {
		return nil, blockers, nil
	}

	avgAfter = make([]int64, len(r.lines))
	for i, line := range r.lines {
		qty -= line.qtyMilli
		value.Sub(value, stockValue(line.qtyMilli, line.costMicros))
		switch {
		case qty == 0:
			avgAfter[i] = r.avgBefore
		case value.Sign() > 0:
			if avgAfter[i], err = roundHalfUpDiv(value, big.NewInt(qty)); err != nil {
				return nil, nil, err
			}
		}
	}
	return avgAfter, nil, nil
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
			// Rows are oldest first, so this one covers everything since the first
			// line.
			target = &reversalTarget{
				balance:            &balance{id: row.BalanceID, locationID: row.LocationID, productID: row.ProductID, batchID: row.BatchID},
				depletedSince:      row.DepletedSince,
				costCorrectedSince: row.CostCorrectedSince,
				expired:            row.IsExpired,
			}
			if err := target.balance.setAmounts(row.BalanceQuantity, row.BalanceAvgCost); err != nil {
				return nil, err
			}
			if target.qtyBefore, err = fromNumeric(row.BalanceBefore, qtyExp); err != nil {
				return nil, fmt.Errorf("inventory: read balance before purchase: %w", err)
			}
			if target.avgBefore, err = fromNumeric(row.AvgCostBefore, costExp); err != nil {
				return nil, fmt.Errorf("inventory: read average cost before purchase: %w", err)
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
func planReversal(targets []*reversalTarget) (plan ReversalPlan, avgAfter [][]int64, err error) {
	avgAfter = make([][]int64, len(targets))
	for i, target := range targets {
		b := target.balance
		var codes []ReversalBlockerCode
		if avgAfter[i], codes, err = target.plan(); err != nil {
			return ReversalPlan{}, nil, fmt.Errorf("inventory: average cost for product %s: %w", b.productID, err)
		}
		for _, code := range codes {
			info := reversalBlockers[code]
			plan.Blockers = append(plan.Blockers, ReversalBlocker{
				Code: code, Remedy: info.remedy, Message: info.message,
				LocationID: b.locationID, ProductID: b.productID, BatchID: b.batchID,
			})
		}
		after := ReversalBalance{
			LocationID: b.locationID, ProductID: b.productID, BatchID: b.batchID,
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
	return plan, avgAfter, nil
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
	plan, _, err := planReversal(targets)
	return plan, err
}

// ReversePurchase takes the stock and value that a purchase added back out, for
// an owner or admin (ErrForbidden), and leaves each average cost as if the
// purchase had never happened. It returns *ReversalBlockedError when that is not
// possible for some balance, even if the product allows negative stock.
//
// reversalID is the purchase_reversals row, which the caller must insert in tx
// before this call: its unique key makes a concurrent second reversal wait
// without holding stock locks. tx must come from database.WithTenant for the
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
	// A new statement, so it sees every movement committed before the locks.
	targets, err := loadReversalTargets(ctx, l.q, principal.TenantID, purchaseID)
	if err != nil {
		return err
	}
	plan, avgAfter, err := planReversal(targets)
	if err != nil {
		return err
	}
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
