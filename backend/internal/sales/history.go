package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// ListSalesFilter narrows the sales history. DateFrom and DateTo are days in
// Colombia as YYYY-MM-DD, both included, or empty.
type ListSalesFilter struct {
	// CreatedBy, when set, keeps only the sales that user recorded. It must be
	// set to a cashier's own ID.
	CreatedBy  *uuid.UUID
	SaleNumber *int64
	DateFrom   string
	DateTo     string
	Limit      int32
	Offset     int32
}

// SaleSummary is one sale of the history. The history never gives a cashier
// TotalCents.
type SaleSummary store.ListSalesRow

// SalePage is a page of the history with the number of sales that match.
type SalePage struct {
	Items []SaleSummary
	Total int64
}

// ListSales returns a page of the sales of tenantID, newest first.
func ListSales(ctx context.Context, db database.Beginner, tenantID uuid.UUID, f ListSalesFilter) (SalePage, error) {
	if f.Limit == 0 {
		f.Limit = defaultListLimit
	}
	if f.Limit < 0 || f.Limit > maxListLimit {
		return SalePage{}, &ValidationError{Field: "limit", Message: fmt.Sprintf("must be between 1 and %d", maxListLimit)}
	}
	if f.Offset < 0 {
		return SalePage{}, &ValidationError{Field: "offset", Message: "must be non-negative"}
	}
	from, err := parseDay("date_from", f.DateFrom)
	if err != nil {
		return SalePage{}, err
	}
	to, err := parseDay("date_to", f.DateTo)
	if err != nil {
		return SalePage{}, err
	}
	if from.Valid && to.Valid && from.Time.After(to.Time) {
		return SalePage{}, &ValidationError{Field: "date_from", Message: "must not be after date_to"}
	}

	var page SalePage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountSales(ctx, store.CountSalesParams{
			TenantID: tenantID, CreatedBy: f.CreatedBy, SaleNumber: f.SaleNumber, DateFrom: from, DateTo: to,
		})
		if err != nil {
			return fmt.Errorf("sales: count sales: %w", err)
		}
		rows, err := q.ListSales(ctx, store.ListSalesParams{
			TenantID: tenantID, CreatedBy: f.CreatedBy, SaleNumber: f.SaleNumber, DateFrom: from, DateTo: to,
			PageLimit: f.Limit, PageOffset: f.Offset,
		})
		if err != nil {
			return fmt.Errorf("sales: list sales: %w", err)
		}
		page = SalePage{Items: make([]SaleSummary, len(rows)), Total: total}
		for i, r := range rows {
			page.Items[i] = SaleSummary(r)
		}
		return nil
	})
	return page, err
}

// parseDay parses a YYYY-MM-DD filter; an empty one is not valid, which means
// no limit.
func parseDay(field, raw string) (pgtype.Date, error) {
	if raw == "" {
		return pgtype.Date{}, nil
	}
	t, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return pgtype.Date{}, &ValidationError{Field: field, Message: "must be a valid YYYY-MM-DD date"}
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}
