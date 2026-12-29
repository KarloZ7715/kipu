package catalog

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// POSSnapshot is everything a point of sale needs to price a cart.
type POSSnapshot struct {
	// TaxRegime is the regime in force today in Colombia.
	TaxRegime string
	Items     []LookupResult
}

// SellableSnapshot returns every active presentation of an active product,
// ordered by product name and then size, with today's tax regime. It is not
// paginated: one statement reads all the items, so none is skipped or repeated.
func SellableSnapshot(ctx context.Context, db database.Beginner, tenantID uuid.UUID) (POSSnapshot, error) {
	var out POSSnapshot
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		today, err := q.BusinessToday(ctx)
		if err != nil {
			return fmt.Errorf("catalog: business date: %w", err)
		}
		profile, err := fiscal.ProfileOn(ctx, tx, tenantID, today)
		if err != nil {
			return err
		}
		out.TaxRegime = profile.TaxRegime

		rows, err := q.ListSellablePresentations(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("catalog: list sellable: %w", err)
		}
		out.Items = make([]LookupResult, 0, len(rows))
		for _, r := range rows {
			item, err := lookupFromSearchRow(store.SearchSellablePresentationsRow(r))
			if err != nil {
				return err
			}
			out.Items = append(out.Items, item)
		}
		return nil
	})
	return out, err
}
