package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// ResolveLocation returns the given location, or the tenant's only one when it
// is nil. It returns a *ValidationError when the location does not exist, or
// when it is nil and the tenant does not have exactly one.
func ResolveLocation(ctx context.Context, db database.Beginner, tenantID uuid.UUID, explicit *uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if explicit != nil {
			location, err := q.GetLocation(ctx, store.GetLocationParams{TenantID: tenantID, ID: *explicit})
			if errors.Is(err, pgx.ErrNoRows) {
				return &ValidationError{Field: "location_id", Message: "location not found"}
			}
			if err != nil {
				return fmt.Errorf("inventory: get location: %w", err)
			}
			id = location.ID
			return nil
		}

		locations, err := q.ListLocations(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("inventory: list locations: %w", err)
		}
		if len(locations) != 1 {
			return &ValidationError{Field: "location_id", Message: "is required unless the business has exactly one location"}
		}
		id = locations[0].ID
		return nil
	})
	return id, err
}
