// Package inventory applies stock movements to the kardex
// (inventory_movements) and keeps stock_balances in sync with it.
package inventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// QtyScale is the number of quantity units per base unit: quantities are
	// NUMERIC(14,3), carried in Go as thousandths.
	QtyScale = 1000
	// CostScale is the number of cost units per currency unit: unit costs are
	// NUMERIC(18,6), carried in Go as millionths.
	CostScale = 1_000_000

	// MaxReasonLength is the maximum length of a movement reason in runes.
	MaxReasonLength = 500

	// MaxMoneyCents matches JS Number.MAX_SAFE_INTEGER so frontend consumers
	// never lose precision.
	MaxMoneyCents int64 = 9_007_199_254_740_991

	qtyExp  = 3
	costExp = 6

	// qtyIntDigits and costIntDigits are how many integer digits fit
	// NUMERIC(14,3) and NUMERIC(18,6).
	qtyIntDigits  = 11
	costIntDigits = 12

	// The largest absolute values that fit NUMERIC(14,3) and NUMERIC(18,6).
	maxQtyMilli   = 99_999_999_999_999
	maxCostMicros = 999_999_999_999_999_999
)

// SourceType identifies the document or operation that caused a kardex
// movement.
type SourceType string

const (
	SourceCatalogImport SourceType = "catalog_import"
	SourcePurchase      SourceType = "purchase"
	SourceSale          SourceType = "sale"
	SourceAdjustment    SourceType = "adjustment"
	// SourceLotAssignment moves stock without a lot into lots when a product
	// starts being tracked by lot. See ConfigureLotTracking.
	SourceLotAssignment SourceType = "lot_assignment"
	// SourceSupplierReturn sends a lot back to its supplier. See DisposeBatch.
	SourceSupplierReturn SourceType = "supplier_return"
	// SourcePurchaseReversal undoes a purchase. See ReversePurchase.
	SourcePurchaseReversal SourceType = "purchase_reversal"
	// SourceCount applies the difference found by a physical count. See
	// CountStock.
	SourceCount SourceType = "count"
	// SourceSaleReturn is stock a customer brought back. See ReturnStock.
	SourceSaleReturn SourceType = "sale_return"
)

// Source identifies the document or operation that caused a batch of
// movements. ID is required for SourcePurchase, SourcePurchaseReversal,
// SourceSale, SourceSaleReturn, and SourceCount, must be nil for SourceCatalogImport, SourceLotAssignment, and
// SourceSupplierReturn, and is optional for SourceAdjustment.
type Source struct {
	Type SourceType
	ID   *uuid.UUID
}

func (s Source) validate() error {
	if s.ID != nil && *s.ID == uuid.Nil {
		return fmt.Errorf("%w: source_id must be nil or non-zero", ErrInvalidMovement)
	}
	switch s.Type {
	case SourcePurchase, SourcePurchaseReversal, SourceSale, SourceSaleReturn, SourceCount:
		if s.ID == nil {
			return fmt.Errorf("%w: %s requires source_id", ErrInvalidMovement, s.Type)
		}
	case SourceCatalogImport, SourceLotAssignment, SourceSupplierReturn:
		if s.ID != nil {
			return fmt.Errorf("%w: %s must not have source_id", ErrInvalidMovement, s.Type)
		}
	case SourceAdjustment:
		// ID is optional.
	default:
		return fmt.Errorf("%w: unknown source type %q", ErrInvalidMovement, s.Type)
	}
	return nil
}

// MovementType is the kind of a kardex movement. Inbound types add stock,
// outbound types remove it, and MovementCostAdjustment only changes its cost; the
// migration enforces the same sign rule.
type MovementType string

const (
	MovementInitialStock  MovementType = "initial_stock"
	MovementPurchaseIn    MovementType = "purchase_in"
	MovementReturnIn      MovementType = "return_in"
	MovementAdjustmentIn  MovementType = "adjustment_in"
	MovementSaleOut       MovementType = "sale_out"
	MovementAdjustmentOut MovementType = "adjustment_out"
	MovementWriteoff      MovementType = "writeoff"
	// MovementCostAdjustment corrects an average cost. See AdjustCost.
	MovementCostAdjustment MovementType = "cost_adjustment"
	// MovementPurchaseReversal takes a purchase's stock out. See ReversePurchase.
	MovementPurchaseReversal MovementType = "purchase_reversal"
)

// inbound reports, for each type ApplyMovements accepts, whether it adds stock.
var inbound = map[MovementType]bool{
	MovementInitialStock:  true,
	MovementPurchaseIn:    true,
	MovementReturnIn:      true,
	MovementAdjustmentIn:  true,
	MovementSaleOut:       false,
	MovementAdjustmentOut: false,
	MovementWriteoff:      false,
}

func validMovementType(t MovementType) bool {
	_, ok := inbound[t]
	return ok || t == MovementCostAdjustment || t == MovementPurchaseReversal
}

var (
	// ErrNoPrincipal is returned when the context has no authenticated user to
	// record as the movements' author.
	ErrNoPrincipal = errors.New("inventory: no authenticated user in context")
	// ErrForbidden is returned when the user's role cannot do the operation.
	ErrForbidden = errors.New("inventory: the user's role does not allow this")
	// ErrInvalidMovement is returned for a movement with an unknown type, a
	// quantity whose sign does not match its type, or a value out of range.
	ErrInvalidMovement = errors.New("inventory: invalid movement")
	// ErrProductNotFound is returned when a movement names a product that
	// does not exist in the principal's tenant.
	ErrProductNotFound = errors.New("inventory: product not found")
	// ErrInsufficientStock matches *InsufficientStockError with errors.Is.
	ErrInsufficientStock = errors.New("inventory: insufficient stock")
	// ErrBatchRequired is returned when a movement of a lot-tracked product
	// names no lot.
	ErrBatchRequired = errors.New("inventory: product requires a lot")
	// ErrBatchNotAllowed is returned when a lot is given for a product that is
	// not tracked by lot.
	ErrBatchNotAllowed = errors.New("inventory: product is not tracked by lot")
	// ErrBatchNotFound is returned for a lot that does not exist in the tenant,
	// or that belongs to another product.
	ErrBatchNotFound = errors.New("inventory: lot not found")
	// ErrBatchExpired is returned when stock of an expired lot would leave in
	// any way other than DisposeBatch.
	ErrBatchExpired = errors.New("inventory: lot is expired")
)

// ExpiredPickError names the sale line whose picked lot expired. It matches
// ErrBatchExpired.
type ExpiredPickError struct {
	// Line and Pick are indexes into the lines given to SellStock and the
	// picks of that line.
	Line, Pick int
	BatchID    uuid.UUID
}

func (e *ExpiredPickError) Error() string {
	return fmt.Sprintf("line %d: %v: %s", e.Line, ErrBatchExpired, e.BatchID)
}

// Is reports whether target is ErrBatchExpired.
func (e *ExpiredPickError) Is(target error) bool { return target == ErrBatchExpired }

// InsufficientStockError is returned when an outbound movement would take a
// balance below zero for a product that does not allow negative stock.
type InsufficientStockError struct {
	LocationID uuid.UUID
	ProductID  uuid.UUID
	BatchID    *uuid.UUID
	// AvailableMilli is the balance before the movement, in thousandths.
	AvailableMilli int64
	// RequestedMilli is the quantity the movement removes, in thousandths.
	RequestedMilli int64
	// ExpiredMilli is the stock in expired lots at the location, which
	// AvailableMilli leaves out. Only a sale without picks sets it.
	ExpiredMilli int64
	// Line and Pick are indexes into the lines given to SellStock and the
	// picks of that line. Line is nil outside a sale, and Pick is nil when the
	// lot, if any, was not chosen by hand.
	Line *int
	Pick *int
}

func (e *InsufficientStockError) Error() string {
	return fmt.Sprintf("inventory: insufficient stock for product %s at location %s: %d/%d available, %d/%d requested",
		e.ProductID, e.LocationID, e.AvailableMilli, QtyScale, e.RequestedMilli, QtyScale)
}

// Is makes errors.Is(err, ErrInsufficientStock) match.
func (e *InsufficientStockError) Is(target error) bool { return target == ErrInsufficientStock }

// Movement is one change to the stock of a product at a location.
type Movement struct {
	LocationID uuid.UUID
	ProductID  uuid.UUID
	// BatchID is nil for stock that is not tracked by lot.
	BatchID *uuid.UUID
	Type    MovementType
	// QtyMilli is the signed change in the product's base unit, in
	// thousandths: positive for inbound types, negative for outbound ones.
	QtyMilli int64
	// UnitCostMicros is the cost of one base unit, in millionths. Inbound types
	// require it and average it in. It must be nil for outbound types, which
	// leave at the balance's average cost. For adjustment_in it is optional: nil
	// enters at the average cost and does not change it.
	UnitCostMicros *int64
	// Reason explains adjustments and writeoffs (required for adjustment_in,
	// adjustment_out, and writeoff).
	Reason *string
}

// requirePrincipal returns the tenant and author of a write.
func requirePrincipal(ctx context.Context) (auth.Principal, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil {
		return auth.Principal{}, ErrNoPrincipal
	}
	return principal, nil
}

// RequireCostManager returns the tenant and author of a cost correction, or
// ErrForbidden unless they are an owner or admin.
func RequireCostManager(ctx context.Context) (auth.Principal, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return auth.Principal{}, err
	}
	if !auth.HasRole(principal.Role, auth.RoleOwner, auth.RoleAdmin) {
		return auth.Principal{}, ErrForbidden
	}
	return principal, nil
}

func requiresReason(t MovementType) bool {
	return t == MovementAdjustmentIn || t == MovementAdjustmentOut || t == MovementWriteoff
}

func normalizeReason(t MovementType, raw *string) (*string, error) {
	if raw == nil {
		if requiresReason(t) {
			return nil, fmt.Errorf("%w: %s requires a reason", ErrInvalidMovement, t)
		}
		return nil, nil
	}
	reason, problem := cleanReason(*raw)
	if problem != "" {
		return nil, fmt.Errorf("%w: reason %s", ErrInvalidMovement, problem)
	}
	return &reason, nil
}

// cleanReason trims raw and describes what is wrong with it, if anything.
func cleanReason(raw string) (reason, problem string) {
	reason = strings.TrimSpace(raw)
	switch {
	case reason == "":
		return "", "must not be blank"
	case utf8.RuneCountInString(reason) > MaxReasonLength:
		return "", fmt.Sprintf("exceeds %d characters", MaxReasonLength)
	case !utf8.ValidString(reason) || strings.ContainsFunc(reason, unicode.IsControl):
		return "", "must not contain control characters"
	}
	return reason, ""
}

func validCost(micros int64) bool { return micros >= 0 && micros <= maxCostMicros }

func (m Movement) validate() (*string, error) {
	in, ok := inbound[m.Type]
	switch {
	case !ok:
		return nil, fmt.Errorf("%w: unknown type %q", ErrInvalidMovement, m.Type)
	case m.LocationID == uuid.Nil || m.ProductID == uuid.Nil:
		return nil, fmt.Errorf("%w: location and product are required", ErrInvalidMovement)
	case m.BatchID != nil && *m.BatchID == uuid.Nil:
		return nil, fmt.Errorf("%w: batch_id must be nil or non-zero", ErrInvalidMovement)
	case in && m.QtyMilli <= 0:
		return nil, fmt.Errorf("%w: %s quantity must be positive", ErrInvalidMovement, m.Type)
	case !in && m.QtyMilli >= 0:
		return nil, fmt.Errorf("%w: %s quantity must be negative", ErrInvalidMovement, m.Type)
	case m.QtyMilli > maxQtyMilli || m.QtyMilli < -maxQtyMilli:
		return nil, fmt.Errorf("%w: quantity out of range", ErrInvalidMovement)
	case !in && m.UnitCostMicros != nil:
		return nil, fmt.Errorf("%w: %s leaves at the average cost and takes no unit cost", ErrInvalidMovement, m.Type)
	case in && m.UnitCostMicros == nil && m.Type != MovementAdjustmentIn:
		return nil, fmt.Errorf("%w: %s requires a unit cost", ErrInvalidMovement, m.Type)
	case m.UnitCostMicros != nil && !validCost(*m.UnitCostMicros):
		return nil, fmt.Errorf("%w: unit cost out of range", ErrInvalidMovement)
	}
	return normalizeReason(m.Type, m.Reason)
}

// ApplyMovements records movements in the kardex and updates the stock
// balances they change, inside tx. tx must come from database.WithTenant for
// the principal's tenant, and the caller commits it together with the
// document (sale, purchase, adjustment) identified by source.
//
// The principal in ctx is the tenant and the created_by of every movement.
// Products are locked first, in ascending order, and then balances in
// (product_id, batch_id, location_id) ascending order, whatever the order of
// movements, so concurrent calls cannot deadlock. An
// outbound movement that would take a balance below zero fails with
// *InsufficientStockError unless the product, or its tenant when the product
// does not say, allows negative stock; a lot never goes negative. On any error
// the caller must roll tx back.
//
// A lot-tracked product needs a BatchID (ErrBatchRequired) and any other product
// must not have one (ErrBatchNotAllowed), except to receive a lot assignment.
// Stock of an expired lot cannot leave here (ErrBatchExpired); see DisposeBatch.
//
// A movement with a UnitCostMicros recalculates stock_balances.avg_cost using
// moving weighted average cost (adopting UnitCostMicros when prior stock is <= 0).
// One without it is recorded at the average cost read under the balance's lock,
// which it leaves unchanged. Opening stock should use ApplyInitialStock, and cost
// corrections AdjustCost or ReversePurchase.
//
// The returned rows are in the same order as movements.
func ApplyMovements(ctx context.Context, tx pgx.Tx, source Source, movements []Movement) ([]store.InventoryMovement, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if err := source.validate(); err != nil {
		return nil, err
	}
	switch source.Type {
	case SourceSupplierReturn:
		return nil, fmt.Errorf("%w: a supplier return needs an approval", ErrInvalidMovement)
	case SourcePurchaseReversal:
		return nil, fmt.Errorf("%w: a purchase is reversed as a whole", ErrInvalidMovement)
	case SourceSaleReturn:
		return nil, fmt.Errorf("%w: returned stock keeps the cost it was sold at", ErrInvalidMovement)
	case SourceCount:
		return nil, fmt.Errorf("%w: a count is recorded with its adjustment", ErrInvalidMovement)
	}
	reasons := make([]*string, len(movements))
	for i, m := range movements {
		reason, err := m.validate()
		if err != nil {
			return nil, fmt.Errorf("movement %d: %w", i, err)
		}
		reasons[i] = reason
	}
	if len(movements) == 0 {
		return []store.InventoryMovement{}, nil
	}

	l := ledger{q: store.New(tx), principal: principal, source: source}
	productIDs := make([]uuid.UUID, len(movements))
	for i, m := range movements {
		productIDs[i] = m.ProductID
	}
	rules, err := lockProductRules(ctx, l.q, principal.TenantID, productIDs)
	if err != nil {
		return nil, err
	}
	for i, m := range movements {
		if err := checkBatchRule(rules[m.ProductID], source.Type, m.BatchID); err != nil {
			return nil, fmt.Errorf("movement %d: %w", i, err)
		}
	}

	order := lockOrder(movements)
	created := make([]store.InventoryMovement, len(movements))
	for start := 0; start < len(order); {
		first := movements[order[start]]
		b, err := l.ensureAndLock(ctx, first.LocationID, first.ProductID, first.BatchID)
		if err != nil {
			return nil, err
		}
		b.allowNegative = rules[first.ProductID].AllowNegativeStock

		end := start
		for ; end < len(order) && compareKeys(first, movements[order[end]]) == 0; end++ {
			i := order[end]
			m := movements[i]
			created[i], err = l.record(ctx, b, entry{
				typ: m.Type, qtyMilli: m.QtyMilli, unitCostMicros: m.UnitCostMicros, reason: reasons[i],
			})
			if err != nil {
				return nil, err
			}
		}
		if err := l.save(ctx, b); err != nil {
			return nil, err
		}
		start = end
	}

	return created, nil
}

// lockOrder returns the indexes of movements sorted by balance key, so equal
// keys are adjacent and balances are always locked in the same order.
func lockOrder(movements []Movement) []int {
	order := make([]int, len(movements))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareKeys(movements[a], movements[b]) })
	return order
}

// compareKeys orders balance keys by product_id, then batch_id (no lot
// first), then location_id. uuid byte order matches PostgreSQL's uuid order.
func compareKeys(a, b Movement) int {
	if c := bytes.Compare(a.ProductID[:], b.ProductID[:]); c != 0 {
		return c
	}
	switch {
	case a.BatchID == nil && b.BatchID != nil:
		return -1
	case a.BatchID != nil && b.BatchID == nil:
		return 1
	case a.BatchID != nil:
		if c := bytes.Compare(a.BatchID[:], b.BatchID[:]); c != 0 {
			return c
		}
	}
	return bytes.Compare(a.LocationID[:], b.LocationID[:])
}

type productRules = store.ListProductInventoryRulesRow

// lockProductRules loads the rules of products and keeps them from changing
// until the transaction ends. It must run before locking any balance.
func lockProductRules(ctx context.Context, q *store.Queries, tenantID uuid.UUID, productIDs []uuid.UUID) (map[uuid.UUID]productRules, error) {
	rows, err := q.ListProductInventoryRules(ctx, store.ListProductInventoryRulesParams{TenantID: tenantID, ProductIds: productIDs})
	if err != nil {
		return nil, fmt.Errorf("inventory: lock product rules: %w", err)
	}
	rules := make(map[uuid.UUID]productRules, len(rows))
	for _, r := range rows {
		rules[r.ProductID] = r
	}
	for _, id := range productIDs {
		if _, ok := rules[id]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrProductNotFound, id)
		}
	}
	return rules, nil
}

func checkBatchRule(rules productRules, source SourceType, batchID *uuid.UUID) error {
	switch {
	case rules.RequiresLot && batchID == nil:
		return fmt.Errorf("%w: %s", ErrBatchRequired, rules.ProductID)
	case !rules.RequiresLot && batchID != nil && source != SourceLotAssignment:
		return fmt.Errorf("%w: %s", ErrBatchNotAllowed, rules.ProductID)
	}
	return nil
}
