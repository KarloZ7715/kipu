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

// DisposalKind is how a lot's stock leaves without being sold.
type DisposalKind string

const (
	DisposalWriteoff       DisposalKind = "writeoff"
	DisposalSupplierReturn DisposalKind = "supplier_return"
)

// ErrDuplicateDisposalID is returned when a movement with the same ID exists,
// such as when the client repeats a request that did succeed.
var ErrDuplicateDisposalID = errors.New("inventory: disposal already exists")

// BatchDisposalInput is stock of a lot to write off or return to its supplier.
type BatchDisposalInput struct {
	// ID is chosen by the client and becomes the movement's ID, so a repeated
	// request is not recorded twice.
	ID         uuid.UUID
	LocationID uuid.UUID
	BatchID    uuid.UUID
	Kind       DisposalKind
	// QtyMilli is positive, in thousandths of the product's base unit.
	QtyMilli int64
	// ReasonCode is optional, and only for a writeoff.
	ReasonCode ReasonCode
	// Reason is required without a ReasonCode.
	Reason string
}

// BatchDisposalResult is a recorded disposal.
type BatchDisposalResult struct {
	MovementID        uuid.UUID
	ProductID         uuid.UUID
	UnitCostMicros    int64
	BalanceAfterMilli int64
	// Reason is the given one without surrounding spaces, or nil.
	Reason       *string
	AuthorizedBy uuid.UUID
	CreatedAt    time.Time
}

// ValidateBatchDisposalInput returns a *ValidationError for invalid input. Call
// it before auth.ApproveByPIN, so invalid input never counts as a PIN attempt.
func ValidateBatchDisposalInput(in BatchDisposalInput) error {
	switch {
	case in.ID == uuid.Nil:
		return &ValidationError{Field: "id", Message: "must not be the nil UUID"}
	case in.LocationID == uuid.Nil:
		return &ValidationError{Field: "location_id", Message: "must not be the nil UUID"}
	case in.BatchID == uuid.Nil:
		return &ValidationError{Field: "batch_id", Message: "must not be the nil UUID"}
	case in.Kind != DisposalWriteoff && in.Kind != DisposalSupplierReturn:
		return &ValidationError{Field: "kind", Message: "must be writeoff or supplier_return"}
	case in.QtyMilli <= 0 || in.QtyMilli > maxQtyMilli:
		return &ValidationError{Field: "quantity", Message: "must be positive and in range"}
	}
	if in.ReasonCode != "" {
		if in.Kind != DisposalWriteoff {
			return &ValidationError{Field: "reason_code", Message: "is only for write-offs"}
		}
		if err := checkReasonCode(in.ReasonCode, MovementWriteoff, true, false); err != nil {
			return err
		}
		if strings.TrimSpace(in.Reason) == "" {
			return nil
		}
	}
	if _, problem := cleanReason(in.Reason); problem != "" {
		return &ValidationError{Field: "reason", Message: problem}
	}
	return nil
}

// DisposeBatch takes stock of a lot, expired or not, out of a location at its
// average cost and records the supervisor who approved it. It is the only way
// out for expired stock. approval comes from auth.ApproveByPIN; DisposeBatch
// returns auth.ErrInvalidPIN when the supervisor can no longer approve.
func DisposeBatch(ctx context.Context, db database.Beginner, approval auth.Approval, in BatchDisposalInput) (BatchDisposalResult, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return BatchDisposalResult{}, err
	}
	if err := ValidateBatchDisposalInput(in); err != nil {
		return BatchDisposalResult{}, err
	}
	var reason, reasonCode *string
	if text := strings.TrimSpace(in.Reason); text != "" {
		reason = &text
	}
	if in.ReasonCode != "" {
		reasonCode = ptrTo(string(in.ReasonCode))
	}
	source, movementType := SourceAdjustment, MovementWriteoff
	if in.Kind == DisposalSupplierReturn {
		source, movementType = SourceSupplierReturn, MovementAdjustmentOut
	}

	var result BatchDisposalResult
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		l := ledger{q: store.New(tx), principal: principal, source: Source{Type: source}}
		batch, err := l.q.GetInventoryBatch(ctx, store.GetInventoryBatchParams{TenantID: principal.TenantID, ID: in.BatchID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBatchNotFound
		}
		if err != nil {
			return fmt.Errorf("inventory: get lot: %w", err)
		}
		if _, err := lockProductRules(ctx, l.q, principal.TenantID, []uuid.UUID{batch.ProductID}); err != nil {
			return err
		}
		// A lot that was never stocked at the location has no row to lock.
		b := &balance{locationID: in.LocationID, productID: batch.ProductID, batchID: &batch.ID}
		row, err := l.q.LockStockBalance(ctx, store.LockStockBalanceParams{
			TenantID: principal.TenantID, LocationID: in.LocationID, ProductID: batch.ProductID, BatchID: &batch.ID,
		})
		if err == nil {
			b, err = balanceFromStore(row)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("inventory: lock stock balance: %w", err)
		}

		// Before the other checks, so repeating a request that did succeed says
		// so even when the stock is gone.
		exists, err := l.q.MovementExists(ctx, store.MovementExistsParams{TenantID: principal.TenantID, ID: in.ID})
		if err != nil {
			return fmt.Errorf("inventory: find disposal: %w", err)
		}
		if exists {
			return ErrDuplicateDisposalID
		}
		if in.ReasonCode == ReasonExpired && !batch.IsExpired {
			return &ValidationError{Field: "reason_code", Message: "is only for an expired lot"}
		}
		authorizedBy, err := approval.Confirm(ctx, tx)
		if err != nil {
			return err
		}

		movement, err := l.record(ctx, b, entry{
			id: &in.ID, typ: movementType, qtyMilli: -in.QtyMilli,
			reason: reason, reasonCode: reasonCode, authorizedBy: &authorizedBy,
		})
		if violates(err, "inventory_movements_pkey") {
			return ErrDuplicateDisposalID
		}
		if err != nil {
			return err
		}
		if err := l.save(ctx, b); err != nil {
			return err
		}
		result = BatchDisposalResult{
			MovementID:        movement.ID,
			ProductID:         batch.ProductID,
			UnitCostMicros:    b.avgMicros,
			BalanceAfterMilli: b.qtyMilli,
			Reason:            reason,
			AuthorizedBy:      authorizedBy,
			CreatedAt:         movement.CreatedAt,
		}
		return nil
	})
	if err != nil {
		return BatchDisposalResult{}, err
	}
	return result, nil
}
