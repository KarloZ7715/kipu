package inventory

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
	defaultPageLimit = 50
	maxPageLimit     = 200
)

// Page selects part of a list.
type Page struct {
	// Limit is 50 when zero.
	Limit  int32
	Offset int32
}

// check validates the page and an optional location filter, and returns the
// limit to use.
func (p Page) check(locationID *uuid.UUID) (int32, error) {
	limit := p.Limit
	if limit == 0 {
		limit = defaultPageLimit
	}
	switch {
	case locationID != nil && *locationID == uuid.Nil:
		return 0, &ValidationError{Field: "location_id", Message: "must be a valid UUID"}
	case limit < 1 || limit > maxPageLimit:
		return 0, &ValidationError{Field: "limit", Message: fmt.Sprintf("must be between 1 and %d", maxPageLimit)}
	case p.Offset < 0:
		return 0, &ValidationError{Field: "offset", Message: "must be >= 0"}
	}
	return limit, nil
}

// LastPurchase is the latest purchase of a product that was not reversed.
type LastPurchase struct {
	PurchaseID uuid.UUID
	// PurchasedOn is a YYYY-MM-DD calendar day.
	PurchasedOn  string
	SupplierName string
}

// NegativeStock is a balance below zero.
type NegativeStock struct {
	ProductID    uuid.UUID
	ProductName  string
	BaseUnit     string
	IsActive     bool
	LocationID   uuid.UUID
	LocationName string
	Quantity     string
	// Since is when the balance last went below zero.
	Since        *time.Time
	LastPurchase *LastPurchase
}

// NegativeStockPage is a page of negative balances with their total.
type NegativeStockPage struct {
	Items []NegativeStock
	Total int64
}

// ListNegativeStock returns the balances below zero, oldest first, including
// those of inactive products.
func ListNegativeStock(ctx context.Context, db database.Beginner, tenantID uuid.UUID, locationID *uuid.UUID, p Page) (NegativeStockPage, error) {
	limit, err := p.check(locationID)
	if err != nil {
		return NegativeStockPage{}, err
	}
	var page NegativeStockPage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountNegativeStock(ctx, store.CountNegativeStockParams{TenantID: tenantID, LocationID: locationID})
		if err != nil {
			return fmt.Errorf("inventory: count negative stock: %w", err)
		}
		rows, err := q.ListNegativeStock(ctx, store.ListNegativeStockParams{
			TenantID: tenantID, LocationID: locationID, RowLimit: limit, RowOffset: p.Offset,
		})
		if err != nil {
			return fmt.Errorf("inventory: list negative stock: %w", err)
		}
		items := make([]NegativeStock, len(rows))
		for i, r := range rows {
			qty, err := formatNumeric(r.Quantity, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: format quantity of product %s: %w", r.ProductID, err)
			}
			items[i] = NegativeStock{
				ProductID: r.ProductID, ProductName: r.ProductName, BaseUnit: r.BaseUnit, IsActive: r.IsActive,
				LocationID: r.LocationID, LocationName: r.LocationName, Quantity: qty, Since: r.Since,
			}
			if r.PurchaseID != nil && r.SupplierName != nil {
				items[i].LastPurchase = &LastPurchase{
					PurchaseID: *r.PurchaseID, PurchasedOn: r.PurchasedOn.Time.Format(time.DateOnly), SupplierName: *r.SupplierName,
				}
			}
		}
		page = NegativeStockPage{Items: items, Total: total}
		return nil
	})
	return page, err
}

// LowStock is a product at or under its minimum.
type LowStock struct {
	ProductID   uuid.UUID
	ProductName string
	BaseUnit    string
	MinStock    string
	// Sellable is the unexpired stock over every location.
	Sellable string
	Expired  string
}

// LowStockPage is a page of low-stock products with their total.
type LowStockPage struct {
	Items []LowStock
	Total int64
}

// ListLowStock returns the active products whose sellable stock is between zero
// and their minimum, the furthest below it first. Products without a minimum are
// left out, and those below zero are in ListNegativeStock.
func ListLowStock(ctx context.Context, db database.Beginner, tenantID uuid.UUID, p Page) (LowStockPage, error) {
	limit, err := p.check(nil)
	if err != nil {
		return LowStockPage{}, err
	}
	var page LowStockPage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountLowStock(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("inventory: count low stock: %w", err)
		}
		rows, err := q.ListLowStock(ctx, store.ListLowStockParams{TenantID: tenantID, RowLimit: limit, RowOffset: p.Offset})
		if err != nil {
			return fmt.Errorf("inventory: list low stock: %w", err)
		}
		items := make([]LowStock, len(rows))
		for i, r := range rows {
			items[i] = LowStock{ProductID: r.ProductID, ProductName: r.ProductName, BaseUnit: r.BaseUnit}
			for _, q := range []struct {
				from pgtype.Numeric
				to   *string
			}{{r.MinStock, &items[i].MinStock}, {r.Sellable, &items[i].Sellable}, {r.Expired, &items[i].Expired}} {
				if *q.to, err = formatNumeric(q.from, qtyExp); err != nil {
					return fmt.Errorf("inventory: format stock of product %s: %w", r.ProductID, err)
				}
			}
		}
		page = LowStockPage{Items: items, Total: total}
		return nil
	})
	return page, err
}

// StockAlerts counts what needs attention.
type StockAlerts struct {
	NegativeCount int64
	LowCount      int64
	// ProductsWithMinStock is zero when low stock cannot be detected yet.
	ProductsWithMinStock int64
	// ExpiredCount is the lot balances with stock whose lot already expired.
	ExpiredCount int64
}

// GetStockAlerts counts the rows of ListNegativeStock and ListLowStock, the
// active products that have a minimum, and the expired rows of
// ListExpiringBatches, inactive products included.
func GetStockAlerts(ctx context.Context, db database.Beginner, tenantID uuid.UUID) (StockAlerts, error) {
	var alerts StockAlerts
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if alerts.NegativeCount, err = q.CountNegativeStock(ctx, store.CountNegativeStockParams{TenantID: tenantID}); err != nil {
			return fmt.Errorf("inventory: count negative stock: %w", err)
		}
		if alerts.LowCount, err = q.CountLowStock(ctx, tenantID); err != nil {
			return fmt.Errorf("inventory: count low stock: %w", err)
		}
		if alerts.ProductsWithMinStock, err = q.CountProductsWithMinStock(ctx, tenantID); err != nil {
			return fmt.Errorf("inventory: count products with a minimum: %w", err)
		}
		// Within -1 days means expired before today. Sharing the query keeps
		// this count equal to the expired rows that list returns.
		if alerts.ExpiredCount, err = q.CountExpiringBatches(ctx, store.CountExpiringBatchesParams{
			TenantID: tenantID, WithinDays: -1, IncludeExpired: true,
		}); err != nil {
			return fmt.Errorf("inventory: count expired lots: %w", err)
		}
		return nil
	})
	return alerts, err
}
