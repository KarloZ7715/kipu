package customers

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// Why a customer's data is suppressed.
const (
	ReasonRequested = "requested"
	ReasonRevoked   = "revoked"
)

// SuppressCustomer erases the identity of a customer for good, including the
// buyer on their receipts. Their sales stay, linked to an anonymous row, so
// reports and cash counts do not change. A customer who owes money cannot be
// suppressed until they pay.
func SuppressCustomer(ctx context.Context, db database.Beginner, p auth.Principal, customerID uuid.UUID, reason string) error {
	if reason != ReasonRequested && reason != ReasonRevoked {
		return &ValidationError{Field: "reason", Message: "must be requested or revoked"}
	}
	return database.WithTenant(ctx, db, p.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		// Waits for the sales in progress, so that the statements below see them.
		if _, err := lock(q.LockCustomer(ctx, store.LockCustomerParams{TenantID: p.TenantID, ID: customerID})); err != nil {
			return err
		}
		debt, err := q.CustomerDebtCents(ctx, store.CustomerDebtCentsParams{TenantID: p.TenantID, CustomerID: customerID})
		if err != nil {
			return fmt.Errorf("customers: get balance: %w", err)
		}
		if debt > 0 {
			return ErrHasBalance
		}
		if err := q.SuppressCustomer(ctx, store.SuppressCustomerParams{TenantID: p.TenantID, ID: customerID}); err != nil {
			return fmt.Errorf("customers: suppress: %w", err)
		}
		// The database only allows this once the customer is suppressed.
		if err := q.DeleteCustomerSaleBuyers(ctx, store.DeleteCustomerSaleBuyersParams{TenantID: p.TenantID, CustomerID: customerID}); err != nil {
			return fmt.Errorf("customers: delete sale buyers: %w", err)
		}
		if err := q.CreateCustomerDataEvent(ctx, store.CreateCustomerDataEventParams{
			TenantID: p.TenantID, CustomerID: customerID, Kind: eventSuppressed, Reason: &reason, CreatedBy: p.UserID,
		}); err != nil {
			return fmt.Errorf("customers: record suppression: %w", err)
		}
		return nil
	})
}
