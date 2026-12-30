package inventory

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// BatchPick is a quantity to take from one lot.
type BatchPick struct {
	BatchID uuid.UUID
	// QtyMilli is positive, in thousandths of the product's base unit.
	QtyMilli int64
}

// SaleLine is a quantity of one product to take out of stock for a sale.
type SaleLine struct {
	LocationID uuid.UUID
	ProductID  uuid.UUID
	// QtyMilli is positive, in thousandths of the product's base unit.
	QtyMilli int64
	// Picks chooses the lots of a lot-tracked product, and must add up to
	// QtyMilli. When empty, the lots that expire first are used.
	Picks []BatchPick
}

func (l SaleLine) validate() error {
	switch {
	case l.LocationID == uuid.Nil || l.ProductID == uuid.Nil:
		return fmt.Errorf("%w: location and product are required", ErrInvalidMovement)
	case l.QtyMilli <= 0 || l.QtyMilli > maxQtyMilli:
		return fmt.Errorf("%w: quantity out of range", ErrInvalidMovement)
	}
	if len(l.Picks) == 0 {
		return nil
	}
	left := l.QtyMilli
	seen := make(map[uuid.UUID]bool, len(l.Picks))
	for _, p := range l.Picks {
		if p.QtyMilli <= 0 || p.QtyMilli > left {
			return fmt.Errorf("%w: lot quantities must be positive and add up to the line quantity", ErrInvalidMovement)
		}
		if seen[p.BatchID] {
			return fmt.Errorf("%w: lot %s is repeated", ErrInvalidMovement, p.BatchID)
		}
		seen[p.BatchID] = true
		left -= p.QtyMilli
	}
	if left != 0 {
		return fmt.Errorf("%w: lot quantities must add up to the line quantity", ErrInvalidMovement)
	}
	return nil
}

// SaleAllocation is the part of a sale line taken from one balance.
type SaleAllocation struct {
	// Line is the index of the line in the lines given to SellStock.
	Line int
	// BatchID is nil for a product that is not tracked by lot.
	BatchID        *uuid.UUID
	QtyMilli       int64
	UnitCostMicros int64
	MovementID     uuid.UUID
}

// lot is the stock of one lot at one location while it is being allocated.
type lot struct {
	batchID   uuid.UUID
	code      string // only set by SuggestFEFO
	expiresOn time.Time
	createdAt time.Time
	expired   bool
	// availableMilli is what is left after the allocations made so far.
	availableMilli int64
	// balance is the locked row, when selling.
	balance *balance
}

// compareFEFO orders lots by expiry, then the order they were registered in.
func compareFEFO(a, b *lot) int {
	return cmp.Or(
		a.expiresOn.Compare(b.expiresOn),
		a.createdAt.Compare(b.createdAt),
		bytes.Compare(a.batchID[:], b.batchID[:]),
	)
}

// allocateFEFO takes up to qtyMilli from the lots that expire first and have not
// expired, and returns what they could not cover. lots must be in compareFEFO
// order.
func allocateFEFO(lots []*lot, qtyMilli int64) (picks []BatchPick, missingMilli int64) {
	for _, l := range lots {
		if qtyMilli == 0 {
			break
		}
		if l.expired || l.availableMilli <= 0 {
			continue
		}
		take := min(l.availableMilli, qtyMilli)
		l.availableMilli -= take
		qtyMilli -= take
		picks = append(picks, BatchPick{BatchID: l.batchID, QtyMilli: take})
	}
	return picks, qtyMilli
}

// expiredStock is what lots holds in expired lots.
func expiredStock(lots []*lot) (qtyMilli int64) {
	for _, l := range lots {
		if l.expired && l.availableMilli > 0 {
			qtyMilli += l.availableMilli
		}
	}
	return qtyMilli
}

// SuggestedPick is a pick with what identifies its lot to a person.
type SuggestedPick struct {
	BatchPick
	LotCode   string
	ExpiresOn time.Time
}

// FEFOSuggestion is how a quantity would be taken from lots right now.
type FEFOSuggestion struct {
	Picks []SuggestedPick
	// MissingMilli is the part that unexpired lots cannot cover.
	MissingMilli int64
}

// SuggestFEFO returns the lots of a location that SellStock would use for
// qtyMilli. It locks nothing, so a concurrent sale can change the answer. It
// returns ErrBatchNotAllowed for a product that is not tracked by lot.
func SuggestFEFO(ctx context.Context, db database.Beginner, tenantID, productID, locationID uuid.UUID, qtyMilli int64) (FEFOSuggestion, error) {
	if qtyMilli <= 0 || qtyMilli > maxQtyMilli {
		return FEFOSuggestion{}, &ValidationError{Field: "quantity", Message: "must be positive and in range"}
	}

	var suggestion FEFOSuggestion
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		product, err := getProduct(ctx, q, tenantID, productID)
		if err != nil {
			return err
		}
		if !product.RequiresLot {
			return ErrBatchNotAllowed
		}
		rows, err := q.ListProductBatches(ctx, store.ListProductBatchesParams{
			TenantID: tenantID, ProductID: productID, LocationID: &locationID,
		})
		if err != nil {
			return fmt.Errorf("inventory: list product lots: %w", err)
		}
		lots, err := lotsFromRows(rows)
		if err != nil {
			return err
		}
		picks, missing := allocateFEFO(lots, qtyMilli)
		byID := make(map[uuid.UUID]*lot, len(lots))
		for _, l := range lots {
			byID[l.batchID] = l
		}
		suggestion = FEFOSuggestion{Picks: make([]SuggestedPick, len(picks)), MissingMilli: missing}
		for i, p := range picks {
			l := byID[p.BatchID]
			suggestion.Picks[i] = SuggestedPick{BatchPick: p, LotCode: l.code, ExpiresOn: l.expiresOn}
		}
		return nil
	})
	return suggestion, err
}

// lotsFromRows returns the lots of rows in compareFEFO order. It skips balances
// without a lot: the query includes them when lot tracking is turned off after
// the product was read, because each statement sees the latest commit.
func lotsFromRows(rows []store.ListProductBatchesRow) ([]*lot, error) {
	lots := make([]*lot, 0, len(rows))
	for _, r := range rows {
		if r.BatchID == nil || r.BatchCreatedAt == nil {
			continue
		}
		available, err := fromNumeric(r.Quantity, qtyExp)
		if err != nil {
			return nil, fmt.Errorf("inventory: read stock of lot %s: %w", r.BatchID, err)
		}
		code := ""
		if r.LotCode != nil {
			code = *r.LotCode
		}
		lots = append(lots, &lot{
			batchID: *r.BatchID, code: code, expiresOn: r.ExpiresOn.Time, createdAt: *r.BatchCreatedAt,
			expired: r.IsExpired, availableMilli: available,
		})
	}
	slices.SortFunc(lots, compareFEFO)
	return lots, nil
}

// SellStock takes the lines of a whole sale out of stock, inside tx, and returns
// what each line took from each balance, in line order. Pass every line in one
// call: that is what makes the lock order the same for all sales. Like
// ApplyMovements, tx must come from database.WithTenant for the principal's
// tenant, and must be rolled back on any error.
//
// Each allocation carries the average cost of its balance at the time of the
// sale. A lot-tracked product uses the picked lots, or splits the line across
// the lots that expire first; expired lots are never sold (ErrBatchExpired for
// a pick) and lots never go negative (*InsufficientStockError). Any other
// product takes no picks (ErrBatchNotAllowed) and follows its negative-stock
// rule.
func SellStock(ctx context.Context, tx pgx.Tx, saleID uuid.UUID, lines []SaleLine) ([]SaleAllocation, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	source := Source{Type: SourceSale, ID: &saleID}
	if err := source.validate(); err != nil {
		return nil, err
	}
	productIDs := make([]uuid.UUID, 0, len(lines))
	linesOf := make(map[uuid.UUID][]int, len(lines))
	for i, line := range lines {
		if err := line.validate(); err != nil {
			return nil, fmt.Errorf("line %d: %w", i, err)
		}
		if _, seen := linesOf[line.ProductID]; !seen {
			productIDs = append(productIDs, line.ProductID)
		}
		linesOf[line.ProductID] = append(linesOf[line.ProductID], i)
	}
	slices.SortFunc(productIDs, compareIDs)

	l := ledger{q: store.New(tx), principal: principal, source: source}
	rules, err := lockProductRules(ctx, l.q, principal.TenantID, productIDs)
	if err != nil {
		return nil, err
	}

	allocations := make([]SaleAllocation, 0, len(lines))
	for _, productID := range productIDs {
		sell := l.sellUnbatched
		if rules[productID].RequiresLot {
			sell = l.sellLots
		}
		sold, err := sell(ctx, rules[productID], lines, linesOf[productID])
		if err != nil {
			return nil, err
		}
		allocations = append(allocations, sold...)
	}
	slices.SortStableFunc(allocations, func(a, b SaleAllocation) int { return cmp.Compare(a.Line, b.Line) })
	return allocations, nil
}

func compareIDs(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }

// locationsOf returns the distinct locations of lines[indexes...], ascending.
func locationsOf(lines []SaleLine, indexes []int) []uuid.UUID {
	ids := make([]uuid.UUID, len(indexes))
	for i, index := range indexes {
		ids[i] = lines[index].LocationID
	}
	slices.SortFunc(ids, compareIDs)
	return slices.Compact(ids)
}

func (l ledger) sellUnbatched(ctx context.Context, rules productRules, lines []SaleLine, indexes []int) ([]SaleAllocation, error) {
	for _, i := range indexes {
		if len(lines[i].Picks) > 0 {
			return nil, fmt.Errorf("line %d: %w: %s", i, ErrBatchNotAllowed, rules.ProductID)
		}
	}

	var allocations []SaleAllocation
	for _, locationID := range locationsOf(lines, indexes) {
		b, err := l.ensureAndLock(ctx, locationID, rules.ProductID, nil)
		if err != nil {
			return nil, err
		}
		b.allowNegative = rules.AllowNegativeStock
		for _, i := range indexes {
			if lines[i].LocationID != locationID {
				continue
			}
			sold, err := l.sell(ctx, b, i, lines[i].QtyMilli)
			if err != nil {
				return nil, err
			}
			allocations = append(allocations, sold)
		}
		if err := l.save(ctx, b); err != nil {
			return nil, err
		}
	}
	return allocations, nil
}

// sellLots locks every lot with stock of the product at the lines' locations with one
// query, decides in memory what each line takes, and then writes it.
func (l ledger) sellLots(ctx context.Context, rules productRules, lines []SaleLine, indexes []int) ([]SaleAllocation, error) {
	rows, err := l.q.LockProductLocationBatches(ctx, store.LockProductLocationBatchesParams{
		TenantID: l.principal.TenantID, ProductID: rules.ProductID, LocationIds: locationsOf(lines, indexes),
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: lock lots: %w", err)
	}
	type key struct{ locationID, batchID uuid.UUID }
	lots := make(map[key]*lot, len(rows))
	byLocation := make(map[uuid.UUID][]*lot)
	for _, r := range rows {
		b := &balance{id: r.ID, locationID: r.LocationID, productID: rules.ProductID, batchID: &r.BatchID}
		if err := b.setAmounts(r.Quantity, r.AvgCost); err != nil {
			return nil, err
		}
		stock := &lot{
			batchID: r.BatchID, expiresOn: r.ExpiresOn.Time, createdAt: r.BatchCreatedAt,
			expired: r.IsExpired, availableMilli: b.qtyMilli, balance: b,
		}
		lots[key{r.LocationID, r.BatchID}] = stock
		byLocation[r.LocationID] = append(byLocation[r.LocationID], stock)
	}
	for _, stocks := range byLocation {
		slices.SortFunc(stocks, compareFEFO)
	}

	// Chosen lots go first, so a line without picks does not use them up.
	picks := make(map[int][]BatchPick, len(indexes))
	for _, i := range indexes {
		for j, p := range lines[i].Picks {
			stock, ok := lots[key{lines[i].LocationID, p.BatchID}]
			if !ok {
				err := l.missingLot(ctx, rules.ProductID, lines[i].LocationID, p)
				var short *InsufficientStockError
				if errors.As(err, &short) {
					short.Line, short.Pick = &i, &j
					return nil, short
				}
				if errors.Is(err, ErrBatchExpired) {
					return nil, &ExpiredPickError{Line: i, Pick: j, BatchID: p.BatchID}
				}
				return nil, fmt.Errorf("line %d: %w", i, err)
			}
			if stock.expired {
				return nil, &ExpiredPickError{Line: i, Pick: j, BatchID: p.BatchID}
			}
			if stock.availableMilli < p.QtyMilli {
				short := insufficientLot(rules.ProductID, lines[i].LocationID, p, stock.availableMilli)
				short.Line, short.Pick = &i, &j
				return nil, short
			}
			stock.availableMilli -= p.QtyMilli
		}
		picks[i] = lines[i].Picks
	}
	for _, i := range indexes {
		if len(picks[i]) > 0 {
			continue
		}
		taken, missing := allocateFEFO(byLocation[lines[i].LocationID], lines[i].QtyMilli)
		if missing > 0 {
			return nil, &InsufficientStockError{
				LocationID:     lines[i].LocationID,
				ProductID:      rules.ProductID,
				AvailableMilli: lines[i].QtyMilli - missing,
				RequestedMilli: lines[i].QtyMilli,
				ExpiredMilli:   expiredStock(byLocation[lines[i].LocationID]),
				Line:           &i,
			}
		}
		picks[i] = taken
	}

	var allocations []SaleAllocation
	changed := make(map[*balance]bool)
	for _, i := range indexes {
		for _, p := range picks[i] {
			b := lots[key{lines[i].LocationID, p.BatchID}].balance
			sold, err := l.sell(ctx, b, i, p.QtyMilli)
			if err != nil {
				return nil, err
			}
			allocations = append(allocations, sold)
			changed[b] = true
		}
	}
	for b := range changed {
		if err := l.save(ctx, b); err != nil {
			return nil, err
		}
	}
	return allocations, nil
}

func (l ledger) sell(ctx context.Context, b *balance, line int, qtyMilli int64) (SaleAllocation, error) {
	cost := b.avgMicros
	row, err := l.record(ctx, b, entry{typ: MovementSaleOut, qtyMilli: -qtyMilli})
	if err != nil {
		var short *InsufficientStockError
		if errors.As(err, &short) {
			short.Line = &line
		}
		return SaleAllocation{}, fmt.Errorf("line %d: %w", line, err)
	}
	return SaleAllocation{Line: line, BatchID: b.batchID, QtyMilli: qtyMilli, UnitCostMicros: cost, MovementID: row.ID}, nil
}

// missingLot explains a picked lot with no stock at the location: it is unknown
// for the product, expired, or just empty there.
func (l ledger) missingLot(ctx context.Context, productID, locationID uuid.UUID, p BatchPick) error {
	batch, err := l.q.GetInventoryBatch(ctx, store.GetInventoryBatchParams{TenantID: l.principal.TenantID, ID: p.BatchID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("inventory: get lot: %w", err)
	}
	if err != nil || batch.ProductID != productID {
		return fmt.Errorf("%w: %s", ErrBatchNotFound, p.BatchID)
	}
	if batch.IsExpired {
		return fmt.Errorf("%w: %s", ErrBatchExpired, p.BatchID)
	}
	return insufficientLot(productID, locationID, p, 0)
}

func insufficientLot(productID, locationID uuid.UUID, p BatchPick, availableMilli int64) *InsufficientStockError {
	return &InsufficientStockError{
		LocationID: locationID, ProductID: productID, BatchID: &p.BatchID,
		AvailableMilli: availableMilli, RequestedMilli: p.QtyMilli,
	}
}
