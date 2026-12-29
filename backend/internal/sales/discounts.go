package sales

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const percentExp int32 = 2

// ErrApprovalRequired is returned when a cashier's discount goes over the limit
// of the business without a supervisor's PIN.
var ErrApprovalRequired = errors.New("sales: a supervisor must approve the discount")

// TotalMismatchError is returned when the client showed another total, for
// example because a price changed.
type TotalMismatchError struct {
	// TotalCents is the right total, before cash rounding.
	TotalCents int64
}

func (e *TotalMismatchError) Error() string {
	return fmt.Sprintf("sales: the total is %d", e.TotalCents)
}

// parseDiscount validates a discount given as an amount or as a percentage, and
// returns the percentage in basis points, or zero when it is an amount. prefix
// ends in a dot when the discount belongs to a line.
func parseDiscount(prefix string, cents int64, percent *string) (bps int64, err error) {
	if cents < 0 || cents > MaxMoneyCents {
		return 0, &ValidationError{
			Field:   prefix + "discount_cents",
			Message: fmt.Sprintf("must be between 0 and %d", MaxMoneyCents),
		}
	}
	if percent == nil {
		return 0, nil
	}
	if cents != 0 {
		return 0, &ValidationError{Field: prefix + "discount_percent", Message: "cannot be combined with discount_cents"}
	}
	if bps, err = parsePercentBps(*percent); err != nil {
		return 0, &ValidationError{Field: prefix + "discount_percent", Message: err.Error()}
	}
	return bps, nil
}

// checkDiscountLimit fails when a cashier gives more discount than the business
// allows and no supervisor approved it.
func checkDiscountLimit(
	ctx context.Context, q *store.Queries, principal auth.Principal, approved bool, lines []pos.LineInput, totals pos.SaleTotals,
) error {
	if approved || auth.HasRole(principal.Role, auth.RoleOwner, auth.RoleAdmin) {
		return nil
	}
	limitBps, err := loadDiscountLimit(ctx, q, principal.TenantID)
	if err != nil {
		return err
	}
	if !pos.WithinDiscountLimit(lines, totals, limitBps) {
		return ErrApprovalRequired
	}
	return nil
}

func loadDiscountLimit(ctx context.Context, q *store.Queries, tenantID uuid.UUID) (int64, error) {
	tenant, err := q.GetTenant(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("sales: get tenant: %w", err)
	}
	limitBps, err := fromNumeric(tenant.CashierDiscountPercent, percentExp)
	if err != nil {
		return 0, fmt.Errorf("sales: cashier discount limit: %w", err)
	}
	return limitBps, nil
}

// DiscountLimit returns the percentage off its list price that a cashier may
// give on a line without a supervisor, with two decimals.
func DiscountLimit(ctx context.Context, db database.Beginner, tenantID uuid.UUID) (string, error) {
	var limitBps int64
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		var err error
		limitBps, err = loadDiscountLimit(ctx, store.New(tx), tenantID)
		return err
	})
	return formatPercentBps(limitBps), err
}

// SetDiscountLimit changes the limit of DiscountLimit. It applies from the next
// sale.
func SetDiscountLimit(ctx context.Context, db database.Beginner, tenantID uuid.UUID, percent string) (string, error) {
	limitBps, err := parsePercentBps(percent)
	if err != nil {
		return "", &ValidationError{Field: "cashier_limit_percent", Message: err.Error()}
	}
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		if err := store.New(tx).SetCashierDiscountPercent(ctx, store.SetCashierDiscountPercentParams{
			ID: tenantID, Percent: toNumeric(limitBps, percentExp),
		}); err != nil {
			return fmt.Errorf("sales: set cashier discount limit: %w", err)
		}
		return nil
	})
	return formatPercentBps(limitBps), err
}
