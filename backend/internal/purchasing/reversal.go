package purchasing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// PurchaseReversal is who undid a purchase, when, and why.
type PurchaseReversal struct {
	ID            uuid.UUID
	Reason        string
	CreatedBy     uuid.UUID
	CreatedByName string
	CreatedAt     time.Time
}

// PlanPurchaseReversal previews ReversePurchase without changing or locking
// anything. It returns inventory.ErrForbidden unless the principal is an owner or
// admin, ErrNotFound, and ErrAlreadyReversed.
func PlanPurchaseReversal(ctx context.Context, db database.Beginner, purchaseID uuid.UUID) (inventory.ReversalPlan, error) {
	principal, err := inventory.RequireCostManager(ctx)
	if err != nil {
		return inventory.ReversalPlan{}, err
	}

	var plan inventory.ReversalPlan
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		reversed, err := store.New(tx).PurchaseIsReversed(ctx, store.PurchaseIsReversedParams{TenantID: principal.TenantID, ID: purchaseID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return fmt.Errorf("purchasing: find reversal: %w", err)
		case reversed:
			return ErrAlreadyReversed
		}
		plan, err = inventory.PlanPurchaseReversal(ctx, tx, purchaseID)
		return err
	})
	return plan, err
}

// ReversePurchase undoes a whole purchase: its stock and cost leave inventory,
// and its supplier invoice number can be entered again. The purchase itself is
// not edited.
//
// It returns inventory.ErrForbidden unless the principal is an owner or admin,
// ErrNotFound, ErrAlreadyReversed, and *inventory.ReversalBlockedError with every
// reason why the stock can no longer be taken back.
func ReversePurchase(ctx context.Context, db database.Beginner, purchaseID uuid.UUID, reason string) (PurchaseDetail, error) {
	principal, err := inventory.RequireCostManager(ctx)
	if err != nil {
		return PurchaseDetail{}, err
	}
	reason, err = normalizeRequiredText("reason", reason, inventory.MaxReasonLength)
	if err != nil {
		return PurchaseDetail{}, err
	}

	var detail PurchaseDetail
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		// First, so a concurrent reversal waits here without holding stock locks.
		reversal, err := q.CreatePurchaseReversal(ctx, store.CreatePurchaseReversalParams{
			TenantID: principal.TenantID, PurchaseID: purchaseID, Reason: reason, CreatedBy: principal.UserID,
		})
		if err != nil {
			return mapReversalWriteError(err)
		}
		if err := inventory.ReversePurchase(ctx, tx, purchaseID, reversal.ID, reason); err != nil {
			var ve *inventory.ValidationError
			if errors.As(err, &ve) {
				return invalid(ve.Field, ve.Message)
			}
			return fmt.Errorf("purchasing: reverse stock: %w", err)
		}
		detail, err = loadPurchaseDetail(ctx, q, principal.TenantID, purchaseID)
		return err
	})
	if err != nil {
		return PurchaseDetail{}, err
	}
	return detail, nil
}

func mapReversalWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case constraintReversalOnce:
			return ErrAlreadyReversed
		case constraintReversalOf:
			return ErrNotFound
		}
	}
	return fmt.Errorf("purchasing: create reversal: %w", err)
}
