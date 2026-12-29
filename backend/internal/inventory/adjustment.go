package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// ReasonCode classifies why stock was moved by hand.
type ReasonCode string

const (
	ReasonShrinkage  ReasonCode = "shrinkage"
	ReasonDamage     ReasonCode = "damage"
	ReasonTheft      ReasonCode = "theft"
	ReasonExpired    ReasonCode = "expired"
	ReasonCountError ReasonCode = "count_error"
	ReasonOther      ReasonCode = "other"
)

var (
	// ErrApprovalRequired is returned when a warehouse user adjusts stock without
	// a supervisor's approval.
	ErrApprovalRequired = errors.New("inventory: supervisor approval required")
	// ErrLotWriteoff is returned for a writeoff of lot stock, which only goes out
	// through DisposeBatch.
	ErrLotWriteoff = errors.New("inventory: lot stock is written off with a batch disposal")
	// ErrMovementIDConflict is returned when a movement with the same ID but
	// other content exists.
	ErrMovementIDConflict = errors.New("inventory: movement ID already used")
)

// checkReasonCode returns a *ValidationError when code does not fit a movement
// of type t. It mirrors inventory_movements_reason_code_valid; change both
// together.
func checkReasonCode(code ReasonCode, t MovementType, hasBatch, hasNote bool) error {
	adjustment := t == MovementAdjustmentIn || t == MovementAdjustmentOut
	var problem string
	switch code {
	case ReasonShrinkage, ReasonDamage, ReasonTheft:
		if t != MovementWriteoff {
			problem = "is only for write-offs"
		}
	case ReasonExpired:
		if t != MovementWriteoff || !hasBatch {
			problem = "is only for write-offs of a lot; use a batch disposal"
		}
	case ReasonCountError:
		if !adjustment {
			problem = "is only for adjustments"
		}
	case ReasonOther:
		switch {
		case !adjustment:
			problem = "is only for adjustments"
		case !hasNote:
			return &ValidationError{Field: "note", Message: "is required when the reason is other"}
		}
	default:
		problem = "is not a known reason"
	}
	if problem != "" {
		return &ValidationError{Field: "reason_code", Message: problem}
	}
	return nil
}

// cleanNote returns the optional note trimmed, or nil when there is none.
func cleanNote(raw *string) (*string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	note, problem := cleanReason(*raw)
	if problem != "" {
		return nil, &ValidationError{Field: "note", Message: problem}
	}
	return &note, nil
}

// requireStockStaff returns the principal when their role may change stock.
func requireStockStaff(ctx context.Context) (auth.Principal, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return auth.Principal{}, err
	}
	if !auth.HasRole(principal.Role, auth.RoleOwner, auth.RoleAdmin, auth.RoleWarehouse) {
		return auth.Principal{}, ErrForbidden
	}
	return principal, nil
}

// AdjustmentInput is a manual change to the stock of one balance.
type AdjustmentInput struct {
	// ID is chosen by the client and becomes the movement's ID, so a repeated
	// request is not recorded twice.
	ID        uuid.UUID
	ProductID uuid.UUID
	// LocationID may be nil in a tenant with a single location.
	LocationID *uuid.UUID
	// BatchID is required for a lot-tracked product and nil for any other.
	BatchID *uuid.UUID
	// Type is adjustment_in, adjustment_out, or writeoff.
	Type MovementType
	// QtyMilli is positive, in thousandths of the product's base unit.
	QtyMilli   int64
	ReasonCode ReasonCode
	// Note is required when ReasonCode is ReasonOther.
	Note *string
	// Approval comes from auth.ApproveByPIN. It is required from a warehouse user
	// and ignored for owners and admins.
	Approval *auth.Approval
}

// AdjustmentResult is a recorded manual adjustment. Every role that can adjust
// reads it, so it has no costs.
type AdjustmentResult struct {
	ID         uuid.UUID
	ProductID  uuid.UUID
	LocationID uuid.UUID
	BatchID    *uuid.UUID
	Type       MovementType
	QtyMilli   int64
	ReasonCode ReasonCode
	Note       *string

	BalanceBeforeMilli int64
	BalanceAfterMilli  int64
	AuthorizedBy       *uuid.UUID
	CreatedBy          uuid.UUID
	CreatedAt          time.Time
	// Replayed reports that an earlier identical request recorded it.
	Replayed bool
}

// PrepareStockAdjustment checks everything about in that does not depend on the
// stock, and returns it with its location resolved and its note trimmed. Call it
// before auth.ApproveByPIN, so an invalid request never counts as a PIN attempt.
func PrepareStockAdjustment(ctx context.Context, db database.Beginner, in AdjustmentInput) (AdjustmentInput, error) {
	principal, err := requireStockStaff(ctx)
	if err != nil {
		return in, err
	}
	switch {
	case in.ID == uuid.Nil:
		return in, &ValidationError{Field: "id", Message: "must not be the nil UUID"}
	case in.ProductID == uuid.Nil:
		return in, &ValidationError{Field: "product_id", Message: "must not be the nil UUID"}
	case in.BatchID != nil && *in.BatchID == uuid.Nil:
		return in, &ValidationError{Field: "batch_id", Message: "must not be the nil UUID"}
	case in.Type != MovementAdjustmentIn && in.Type != MovementAdjustmentOut && in.Type != MovementWriteoff:
		return in, &ValidationError{Field: "type", Message: "must be adjustment_in, adjustment_out, or writeoff"}
	case in.QtyMilli <= 0 || in.QtyMilli > maxQtyMilli:
		return in, &ValidationError{Field: "quantity", Message: "must be positive and in range"}
	}
	if in.Note, err = cleanNote(in.Note); err != nil {
		return in, err
	}
	if in.Type == MovementWriteoff && in.BatchID != nil {
		return in, ErrLotWriteoff
	}
	if err := checkReasonCode(in.ReasonCode, in.Type, in.BatchID != nil, in.Note != nil); err != nil {
		return in, err
	}
	locationID, err := ResolveLocation(ctx, db, principal.TenantID, in.LocationID)
	if err != nil {
		return in, err
	}
	in.LocationID = &locationID
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := lockAdjustedProduct(ctx, q, principal.TenantID, in); err != nil {
			return err
		}
		if in.BatchID != nil {
			_, err := getProductBatch(ctx, q, principal.TenantID, in.ProductID, *in.BatchID)
			return err
		}
		return nil
	})
	return in, err
}

// lockAdjustedProduct locks the product of in and checks its lot rule, unless a
// movement with in.ID exists: the rule may have changed since it was recorded,
// and AdjustStock compares the request with it.
func lockAdjustedProduct(ctx context.Context, q *store.Queries, tenantID uuid.UUID, in AdjustmentInput) error {
	rules, err := lockProductRules(ctx, q, tenantID, []uuid.UUID{in.ProductID})
	if err != nil {
		return err
	}
	ruleErr := checkBatchRule(rules[in.ProductID], SourceAdjustment, in.BatchID)
	if in.Type == MovementWriteoff && rules[in.ProductID].RequiresLot {
		ruleErr = ErrLotWriteoff
	}
	if ruleErr == nil {
		return nil
	}
	exists, err := q.MovementExists(ctx, store.MovementExistsParams{TenantID: tenantID, ID: in.ID})
	if err != nil {
		return fmt.Errorf("inventory: find movement: %w", err)
	}
	if exists {
		return nil
	}
	return ruleErr
}

func getProductBatch(ctx context.Context, q *store.Queries, tenantID, productID, batchID uuid.UUID) (store.GetInventoryBatchRow, error) {
	batch, err := q.GetInventoryBatch(ctx, store.GetInventoryBatchParams{TenantID: tenantID, ID: batchID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && batch.ProductID != productID) {
		return store.GetInventoryBatchRow{}, ErrBatchNotFound
	}
	if err != nil {
		return store.GetInventoryBatchRow{}, fmt.Errorf("inventory: get lot: %w", err)
	}
	return batch, nil
}

// AdjustStock adds or removes stock by hand. Stock leaves at the average cost
// and enters at it, leaving it unchanged.
//
// Outbound adjustments never take a balance below zero, even when the product
// allows negative stock (*InsufficientStockError), and never take expired stock
// (ErrBatchExpired). Repeating a request returns the recorded movement, even
// after the stock is gone; the same ID with other content returns
// ErrMovementIDConflict.
func AdjustStock(ctx context.Context, db database.Beginner, in AdjustmentInput) (AdjustmentResult, error) {
	in, err := PrepareStockAdjustment(ctx, db, in)
	if err != nil {
		return AdjustmentResult{}, err
	}
	// Preparing already checked the role.
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return AdjustmentResult{}, err
	}
	needsApproval := principal.Role == auth.RoleWarehouse
	if needsApproval && in.Approval == nil {
		return AdjustmentResult{}, ErrApprovalRequired
	}
	delta := in.QtyMilli
	if in.Type != MovementAdjustmentIn {
		delta = -delta
	}
	code := string(in.ReasonCode)

	var result AdjustmentResult
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		l := ledger{q: store.New(tx), principal: principal, source: Source{Type: SourceAdjustment}}
		if err := lockAdjustedProduct(ctx, l.q, principal.TenantID, in); err != nil {
			return err
		}
		b, err := l.ensureAndLock(ctx, *in.LocationID, in.ProductID, in.BatchID)
		if err != nil {
			return err
		}

		// Before the stock checks, so repeating a request that did succeed
		// returns it even when the stock is gone.
		movement, err := l.q.GetMovement(ctx, store.GetMovementParams{TenantID: principal.TenantID, ID: in.ID})
		replayed := err == nil
		switch {
		case replayed:
			recorded, err := fromNumeric(movement.QuantityDelta, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: read movement %s: %w", movement.ID, err)
			}
			same := equalPtr(movement.SourceType, ptrTo(string(l.source.Type))) &&
				movement.LocationID == *in.LocationID && movement.ProductID == in.ProductID &&
				equalPtr(movement.BatchID, in.BatchID) && movement.MovementType == string(in.Type) &&
				recorded == delta && equalPtr(movement.ReasonCode, &code) &&
				equalPtr(movement.Reason, in.Note) && movement.CreatedBy == principal.UserID
			if !same {
				return ErrMovementIDConflict
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("inventory: find movement: %w", err)
		default:
			if delta < 0 && in.BatchID != nil {
				batch, err := getProductBatch(ctx, l.q, principal.TenantID, in.ProductID, *in.BatchID)
				if err != nil {
					return err
				}
				if batch.IsExpired {
					return ErrBatchExpired
				}
			}
			var authorizedBy *uuid.UUID
			if needsApproval {
				id, err := in.Approval.Confirm(ctx, tx)
				if err != nil {
					return err
				}
				authorizedBy = &id
			}
			movement, err = l.record(ctx, b, entry{
				id: &in.ID, typ: in.Type, qtyMilli: delta,
				reason: in.Note, reasonCode: &code, authorizedBy: authorizedBy,
			})
			if violates(err, "inventory_movements_pkey") {
				return ErrMovementIDConflict
			}
			if err != nil {
				return err
			}
			if err := l.save(ctx, b); err != nil {
				return err
			}
		}

		after, err := fromNumeric(movement.BalanceAfter, qtyExp)
		if err != nil {
			return fmt.Errorf("inventory: read movement %s: %w", movement.ID, err)
		}
		result = AdjustmentResult{
			ID: movement.ID, ProductID: movement.ProductID, LocationID: movement.LocationID, BatchID: movement.BatchID,
			Type: in.Type, QtyMilli: in.QtyMilli, ReasonCode: in.ReasonCode, Note: movement.Reason,
			BalanceBeforeMilli: after - delta, BalanceAfterMilli: after,
			AuthorizedBy: movement.AuthorizedBy, CreatedBy: movement.CreatedBy, CreatedAt: movement.CreatedAt,
			Replayed: replayed,
		}
		return nil
	})
	if err != nil {
		return AdjustmentResult{}, err
	}
	return result, nil
}

func ptrTo[T any](v T) *T { return &v }

// equalPtr reports whether both are nil or point to equal values.
func equalPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
