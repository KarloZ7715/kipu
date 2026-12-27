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

	qtyExp  = 3
	costExp = 6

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
)

// Source identifies the document or operation that caused a batch of
// movements. ID is required for SourcePurchase and SourceSale, must be nil
// for SourceCatalogImport, and is optional for SourceAdjustment.
type Source struct {
	Type SourceType
	ID   *uuid.UUID
}

func (s Source) validate() error {
	if s.ID != nil && *s.ID == uuid.Nil {
		return fmt.Errorf("%w: source_id must be nil or non-zero", ErrInvalidMovement)
	}
	switch s.Type {
	case SourcePurchase, SourceSale:
		if s.ID == nil {
			return fmt.Errorf("%w: %s requires source_id", ErrInvalidMovement, s.Type)
		}
	case SourceCatalogImport:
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

// MovementType is the kind of a kardex movement. Inbound types add stock and
// outbound types remove it; the migration enforces the same sign rule.
type MovementType string

const (
	MovementInitialStock  MovementType = "initial_stock"
	MovementPurchaseIn    MovementType = "purchase_in"
	MovementReturnIn      MovementType = "return_in"
	MovementAdjustmentIn  MovementType = "adjustment_in"
	MovementSaleOut       MovementType = "sale_out"
	MovementAdjustmentOut MovementType = "adjustment_out"
	MovementWriteoff      MovementType = "writeoff"
)

// inbound reports, for each known type, whether it adds stock.
var inbound = map[MovementType]bool{
	MovementInitialStock:  true,
	MovementPurchaseIn:    true,
	MovementReturnIn:      true,
	MovementAdjustmentIn:  true,
	MovementSaleOut:       false,
	MovementAdjustmentOut: false,
	MovementWriteoff:      false,
}

var (
	// ErrNoPrincipal is returned when the context has no authenticated user to
	// record as the movements' author.
	ErrNoPrincipal = errors.New("inventory: no authenticated user in context")
	// ErrInvalidMovement is returned for a movement with an unknown type, a
	// quantity whose sign does not match its type, or a value out of range.
	ErrInvalidMovement = errors.New("inventory: invalid movement")
	// ErrProductNotFound is returned when a movement names a product that
	// does not exist in the principal's tenant.
	ErrProductNotFound = errors.New("inventory: product not found")
	// ErrInsufficientStock matches *InsufficientStockError with errors.Is.
	ErrInsufficientStock = errors.New("inventory: insufficient stock")
)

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
	// UnitCostMicros is the cost of one base unit, in millionths.
	UnitCostMicros int64
	// Reason explains adjustments and writeoffs (required for adjustment_in,
	// adjustment_out, and writeoff).
	Reason *string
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
	trimmed := strings.TrimSpace(*raw)
	switch {
	case trimmed == "":
		return nil, fmt.Errorf("%w: reason must not be blank", ErrInvalidMovement)
	case utf8.RuneCountInString(trimmed) > MaxReasonLength:
		return nil, fmt.Errorf("%w: reason exceeds %d characters", ErrInvalidMovement, MaxReasonLength)
	case !utf8.ValidString(trimmed) || strings.ContainsFunc(trimmed, unicode.IsControl):
		return nil, fmt.Errorf("%w: reason must not contain control characters", ErrInvalidMovement)
	}
	return &trimmed, nil
}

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
	case m.UnitCostMicros < 0 || m.UnitCostMicros > maxCostMicros:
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
// Balances are locked in (product_id, batch_id, location_id) ascending order,
// whatever the order of movements, so concurrent calls cannot deadlock. An
// outbound movement that would take a balance below zero fails with
// *InsufficientStockError unless the product, or its tenant when the product
// does not say, allows negative stock. On any error the caller must roll tx
// back.
//
// Each MovementPurchaseIn recalculates stock_balances.avg_cost using moving
// weighted average cost (adopting UnitCostMicros when prior stock is <= 0).
// Other movement types leave avg_cost unchanged; opening stock should use
// ApplyInitialStock.
//
// The returned rows are in the same order as movements.
func ApplyMovements(ctx context.Context, tx pgx.Tx, source Source, movements []Movement) ([]store.InventoryMovement, error) {
	principal, ok := auth.PrincipalFromContext(ctx)
	if !ok || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil {
		return nil, ErrNoPrincipal
	}
	if err := source.validate(); err != nil {
		return nil, err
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

	q := store.New(tx)
	allowNegative, err := negativeStockRules(ctx, q, principal.TenantID, movements)
	if err != nil {
		return nil, err
	}

	order := lockOrder(movements)
	created := make([]store.InventoryMovement, len(movements))
	for start := 0; start < len(order); {
		end := start + 1
		for end < len(order) && compareKeys(movements[order[start]], movements[order[end]]) == 0 {
			end++
		}
		group := order[start:end]
		if err := applyToBalance(ctx, q, principal, source, allowNegative[movements[group[0]].ProductID], movements, reasons, group, created); err != nil {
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

func negativeStockRules(ctx context.Context, q *store.Queries, tenantID uuid.UUID, movements []Movement) (map[uuid.UUID]bool, error) {
	ids := make([]uuid.UUID, 0, len(movements))
	for _, m := range movements {
		if !slices.Contains(ids, m.ProductID) {
			ids = append(ids, m.ProductID)
		}
	}

	rows, err := q.ListNegativeStockRules(ctx, store.ListNegativeStockRulesParams{TenantID: tenantID, ProductIds: ids})
	if err != nil {
		return nil, fmt.Errorf("inventory: load negative-stock rules: %w", err)
	}
	rules := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		rules[r.ProductID] = r.AllowNegativeStock
	}
	for _, id := range ids {
		if _, ok := rules[id]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrProductNotFound, id)
		}
	}
	return rules, nil
}

// applyToBalance locks the balance shared by movements[group...], records
// those movements in order, and writes the resulting quantity.
func applyToBalance(ctx context.Context, q *store.Queries, p auth.Principal, source Source, allowNegative bool,
	movements []Movement, reasons []*string, group []int, created []store.InventoryMovement,
) error {
	first := movements[group[0]]
	key := store.LockStockBalanceParams{
		TenantID:   p.TenantID,
		LocationID: first.LocationID,
		ProductID:  first.ProductID,
		BatchID:    first.BatchID,
	}
	if err := q.EnsureStockBalance(ctx, store.EnsureStockBalanceParams(key)); err != nil {
		return fmt.Errorf("inventory: ensure stock balance: %w", err)
	}
	balance, err := q.LockStockBalance(ctx, key)
	if err != nil {
		return fmt.Errorf("inventory: lock stock balance: %w", err)
	}
	qty, err := fromNumeric(balance.Quantity, qtyExp)
	if err != nil {
		return fmt.Errorf("inventory: read stock balance %s: %w", balance.ID, err)
	}
	avg, err := fromNumeric(balance.AvgCost, costExp)
	if err != nil {
		return fmt.Errorf("inventory: read stock avg_cost %s: %w", balance.ID, err)
	}

	sourceType := string(source.Type)
	for _, i := range group {
		m := movements[i]
		next := qty + m.QtyMilli
		if next > maxQtyMilli || next < -maxQtyMilli {
			return fmt.Errorf("%w: resulting balance out of range", ErrInvalidMovement)
		}
		if m.QtyMilli < 0 && next < 0 && !allowNegative {
			return &InsufficientStockError{
				LocationID:     m.LocationID,
				ProductID:      m.ProductID,
				BatchID:        m.BatchID,
				AvailableMilli: qty,
				RequestedMilli: -m.QtyMilli,
			}
		}

		if m.Type == MovementPurchaseIn {
			nextAvg, err := movingAverageCost(qty, avg, m.QtyMilli, m.UnitCostMicros)
			if err != nil {
				return fmt.Errorf("inventory: moving average cost: %w", err)
			}
			avg = nextAvg
		}

		row, err := q.CreateMovement(ctx, store.CreateMovementParams{
			TenantID:      p.TenantID,
			LocationID:    m.LocationID,
			ProductID:     m.ProductID,
			BatchID:       m.BatchID,
			MovementType:  string(m.Type),
			QuantityDelta: toNumeric(m.QtyMilli, qtyExp),
			UnitCost:      toNumeric(m.UnitCostMicros, costExp),
			CreatedBy:     p.UserID,
			SourceType:    &sourceType,
			SourceID:      source.ID,
			Reason:        reasons[i],
			BalanceAfter:  toNumeric(next, qtyExp),
			AvgCostAfter:  toNumeric(avg, costExp),
		})
		if err != nil {
			return fmt.Errorf("inventory: create movement: %w", err)
		}
		created[i] = row
		qty = next
	}

	if _, err := q.UpdateStockBalance(ctx, store.UpdateStockBalanceParams{
		Quantity: toNumeric(qty, qtyExp),
		AvgCost:  toNumeric(avg, costExp),
		TenantID: p.TenantID,
		ID:       balance.ID,
	}); err != nil {
		return fmt.Errorf("inventory: update stock balance: %w", err)
	}
	return nil
}
