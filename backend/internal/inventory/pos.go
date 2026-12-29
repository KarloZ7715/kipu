package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// ErrSessionNotFound is returned for a cash session that does not exist in the
// tenant.
var ErrSessionNotFound = errors.New("inventory: cash session not found")

// POSLot is the unexpired stock of one lot at a location, without its cost.
type POSLot struct {
	BatchID   uuid.UUID
	LotCode   string
	ExpiresOn time.Time
	QtyMilli  int64
}

// POSProduct is what a point of sale may know about a product's stock at its
// location. It has no costs.
type POSProduct struct {
	ProductID   uuid.UUID
	IsActive    bool
	RequiresLot bool
	// AllowNegativeStock is the rule SellStock applies, so it is false for a
	// lot-tracked product.
	AllowNegativeStock bool
	// SellableMilli is the stock that has not expired. Only a product without
	// lots can have it below zero.
	SellableMilli int64
	ExpiredMilli  int64
	// Lots are the unexpired lots with stock, soonest expiry first.
	Lots []POSLot
}

// POSAvailability is the stock of some products where a cash session sells.
type POSAvailability struct {
	LocationID uuid.UUID
	Products   []POSProduct
}

// AvailabilityForSession returns the stock, at the location of the session's
// register, of the products that exist in the tenant, in the order given.
// Unknown IDs are left out. It locks nothing, so a concurrent sale can change
// the answer.
func AvailabilityForSession(ctx context.Context, db database.Beginner, tenantID, sessionID uuid.UUID, productIDs []uuid.UUID) (POSAvailability, error) {
	var out POSAvailability
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		locationID, err := q.GetCashSessionLocation(ctx, store.GetCashSessionLocationParams{
			TenantID: tenantID, SessionID: sessionID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSessionNotFound
		}
		if err != nil {
			return fmt.Errorf("inventory: get session location: %w", err)
		}
		out.LocationID = locationID

		rows, err := q.ListPOSAvailability(ctx, store.ListPOSAvailabilityParams{
			TenantID: tenantID, LocationID: locationID, ProductIds: productIDs,
		})
		if err != nil {
			return fmt.Errorf("inventory: list availability: %w", err)
		}
		byID, err := posProducts(rows)
		if err != nil {
			return err
		}
		out.Products = make([]POSProduct, 0, len(byID))
		for _, id := range productIDs {
			if p, ok := byID[id]; ok {
				out.Products = append(out.Products, *p)
				delete(byID, id)
			}
		}
		return nil
	})
	return out, err
}

// posProducts adds up the balances of each product. rows must list the lots of a
// product in the order to sell them.
func posProducts(rows []store.ListPOSAvailabilityRow) (map[uuid.UUID]*POSProduct, error) {
	products := make(map[uuid.UUID]*POSProduct)
	for _, r := range rows {
		p, ok := products[r.ProductID]
		if !ok {
			p = &POSProduct{
				ProductID: r.ProductID, IsActive: r.IsActive, RequiresLot: r.RequiresLot,
				AllowNegativeStock: r.AllowNegativeStock, Lots: []POSLot{},
			}
			products[r.ProductID] = p
		}
		// A product keeps the balances it had before lot tracking was turned on
		// or off. SellStock ignores them, and so does this.
		if !r.Quantity.Valid || (r.BatchID != nil) != r.RequiresLot {
			continue
		}
		qty, err := fromNumeric(r.Quantity, qtyExp)
		if err != nil {
			return nil, fmt.Errorf("inventory: read stock of product %s: %w", r.ProductID, err)
		}
		switch {
		case r.BatchID == nil:
			p.SellableMilli += qty
		case qty <= 0:
		case r.IsExpired:
			p.ExpiredMilli += qty
		default:
			p.SellableMilli += qty
			code := ""
			if r.LotCode != nil {
				code = *r.LotCode
			}
			p.Lots = append(p.Lots, POSLot{BatchID: *r.BatchID, LotCode: code, ExpiresOn: r.ExpiresOn.Time, QtyMilli: qty})
		}
	}
	return products, nil
}
