package inventory

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/unicode/norm"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// maxExpiringDays bounds how far ahead ListExpiringBatches looks.
	maxExpiringDays = 3650

	defaultExpiringLimit = 50
	maxExpiringLimit     = 200
)

// Expiry dates outside this range are typing mistakes.
var (
	minExpiresOn = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	maxExpiresOn = time.Date(2100, time.December, 31, 0, 0, 0, 0, time.UTC)
)

// lotCodePattern matches the lot_code CHECK of inventory_batches.
var lotCodePattern = regexp.MustCompile(`^[A-Z0-9]([A-Z0-9 ./_-]{0,38}[A-Z0-9])?$`)

// ErrBatchExpiryConflict matches *BatchExpiryConflictError with errors.Is.
var ErrBatchExpiryConflict = errors.New("inventory: lot is registered with another expiry date")

// BatchExpiryConflictError is returned when a lot already exists with an expiry
// date other than the given one. Lots are immutable, so one of the two dates is
// a mistake.
type BatchExpiryConflictError struct {
	LotCode             string
	RegisteredExpiresOn time.Time
}

func (e *BatchExpiryConflictError) Error() string {
	return fmt.Sprintf("%v: %s expires on %s", ErrBatchExpiryConflict, e.LotCode, e.RegisteredExpiresOn.Format(time.DateOnly))
}

func (e *BatchExpiryConflictError) Unwrap() error { return ErrBatchExpiryConflict }

// Batch is a lot of one product.
type Batch struct {
	ID        uuid.UUID
	ProductID uuid.UUID
	LotCode   string
	// ExpiresOn is the last calendar day the lot can be sold, at midnight UTC.
	ExpiresOn time.Time
}

// NormalizeLotCode returns the form in which a lot code is stored, so the same
// printed code is always the same lot: uppercase and with single spaces. It
// returns a *ValidationError when the code is not 1 to 40 letters, digits,
// spaces, or . / _ - starting and ending with a letter or digit.
func NormalizeLotCode(raw string) (string, error) {
	code := strings.ToUpper(strings.Join(strings.Fields(norm.NFC.String(raw)), " "))
	if !lotCodePattern.MatchString(code) {
		return "", &ValidationError{
			Field:   "lot_code",
			Message: "must be 1 to 40 letters, digits, spaces, or . / _ - and start and end with a letter or digit",
		}
	}
	return code, nil
}

// GetOrCreateBatch returns the product's lot with lotCode, creating it when it
// does not exist. Only the calendar day of expiresOn counts. It returns a
// *BatchExpiryConflictError when the lot has another expiry date, and a
// *ValidationError when expiresOn is not between 2000-01-01 and 2100-12-31.
//
// tx must come from database.WithTenant for the principal's tenant. To avoid
// deadlocks, call it before locking balances (ApplyMovements), and in ascending
// (product ID, normalized lot code) order when creating several.
func GetOrCreateBatch(ctx context.Context, tx pgx.Tx, productID uuid.UUID, lotCode string, expiresOn time.Time) (Batch, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return Batch{}, err
	}
	code, err := NormalizeLotCode(lotCode)
	if err != nil {
		return Batch{}, err
	}
	if err := ValidateExpiresOn(expiresOn); err != nil {
		return Batch{}, err
	}

	q := store.New(tx)
	if _, err := lockProductRules(ctx, q, principal.TenantID, []uuid.UUID{productID}); err != nil {
		return Batch{}, err
	}
	day := calendarDay(expiresOn)
	// DO NOTHING waits for a concurrent insert of the same lot, so the read
	// below always finds a row.
	if err := q.EnsureInventoryBatch(ctx, store.EnsureInventoryBatchParams{
		TenantID:  principal.TenantID,
		ProductID: productID,
		LotCode:   code,
		ExpiresOn: pgtype.Date{Time: day, Valid: true},
		CreatedBy: principal.UserID,
	}); err != nil {
		return Batch{}, fmt.Errorf("inventory: create lot: %w", err)
	}
	row, err := q.GetInventoryBatchByLot(ctx, store.GetInventoryBatchByLotParams{
		TenantID: principal.TenantID, ProductID: productID, LotCode: code,
	})
	if err != nil {
		return Batch{}, fmt.Errorf("inventory: get lot: %w", err)
	}
	if registered := calendarDay(row.ExpiresOn.Time); !registered.Equal(day) {
		return Batch{}, &BatchExpiryConflictError{LotCode: code, RegisteredExpiresOn: registered}
	}
	return Batch{ID: row.ID, ProductID: row.ProductID, LotCode: row.LotCode, ExpiresOn: day}, nil
}

// ValidateExpiresOn returns a *ValidationError when an expiry date is not between
// 2000-01-01 and 2100-12-31.
func ValidateExpiresOn(t time.Time) error {
	if problem := checkExpiresOn(t); problem != "" {
		return &ValidationError{Field: "expires_on", Message: problem}
	}
	return nil
}

// checkExpiresOn describes what is wrong with an expiry date, if anything.
func checkExpiresOn(t time.Time) (problem string) {
	if t.IsZero() {
		return "is required"
	}
	if day := calendarDay(t); day.Before(minExpiresOn) || day.After(maxExpiresOn) {
		return fmt.Sprintf("must be between %s and %s", minExpiresOn.Format(time.DateOnly), maxExpiresOn.Format(time.DateOnly))
	}
	return ""
}

func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func formatDate(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format(time.DateOnly)
	return &s
}

// BatchBalance is the stock of one lot at one location. The lot fields are nil
// for a product that is not tracked by lot.
type BatchBalance struct {
	BatchID *uuid.UUID
	LotCode *string
	// ExpiresOn is a YYYY-MM-DD calendar day.
	ExpiresOn    *string
	Expired      bool
	LocationID   uuid.UUID
	LocationName string
	Quantity     string
	AvgCost      *string
	// StockVersion identifies the last change to Quantity, nil without one. See
	// CountInput.
	StockVersion *uuid.UUID
}

// ProductBatches is a product's stock by lot, soonest expiry first.
type ProductBatches struct {
	ProductID   uuid.UUID
	ProductName string
	BaseUnit    string
	RequiresLot bool
	IsMedicine  bool
	OnHand      string
	// Sellable and Expired split the positive stock by whether its lot expired.
	Sellable string
	Expired  string
	// AvgCost is the average cost of the positive stock, weighted by quantity.
	// Without any, it is the cost of the only balance, if there is just one.
	AvgCost  *string
	Balances []BatchBalance
}

// ListProductBatches returns a product's stock by lot and location. includeCosts
// must be true only for roles allowed to see costs (owner, admin).
func ListProductBatches(ctx context.Context, db database.Beginner, tenantID, productID uuid.UUID, includeCosts bool) (ProductBatches, error) {
	var result ProductBatches
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		product, err := getProduct(ctx, q, tenantID, productID)
		if err != nil {
			return err
		}
		rows, err := q.ListProductBatches(ctx, store.ListProductBatchesParams{TenantID: tenantID, ProductID: productID})
		if err != nil {
			return fmt.Errorf("inventory: list product lots: %w", err)
		}

		var onHand, sellable, expired int64
		value := new(big.Int)
		balances := make([]BatchBalance, len(rows))
		var lastAvg int64
		for i, r := range rows {
			b := balance{locationID: r.LocationID, productID: productID, batchID: r.BatchID}
			if err := b.setAmounts(r.Quantity, r.AvgCost); err != nil {
				return err
			}
			onHand += b.qtyMilli
			if b.qtyMilli > 0 {
				if r.IsExpired {
					expired += b.qtyMilli
				} else {
					sellable += b.qtyMilli
				}
				value.Add(value, new(big.Int).Mul(big.NewInt(b.qtyMilli), big.NewInt(b.avgMicros)))
			}
			lastAvg = b.avgMicros

			balances[i] = BatchBalance{
				BatchID:      r.BatchID,
				LotCode:      r.LotCode,
				ExpiresOn:    formatDate(r.ExpiresOn),
				Expired:      r.IsExpired,
				LocationID:   r.LocationID,
				LocationName: r.LocationName,
				Quantity:     formatScaledInt(b.qtyMilli, qtyExp),
				StockVersion: r.StockVersion,
			}
			if includeCosts {
				avg := formatScaledInt(b.avgMicros, costExp)
				balances[i].AvgCost = &avg
			}
		}

		result = ProductBatches{
			ProductID:   productID,
			ProductName: product.Name,
			BaseUnit:    product.BaseUnit,
			RequiresLot: product.RequiresLot,
			IsMedicine:  product.IsMedicine,
			OnHand:      formatScaledInt(onHand, qtyExp),
			Sellable:    formatScaledInt(sellable, qtyExp),
			Expired:     formatScaledInt(expired, qtyExp),
			Balances:    balances,
		}
		positive := sellable + expired
		if !includeCosts || (positive == 0 && len(rows) != 1) {
			return nil
		}
		avg := lastAvg
		if positive > 0 {
			if avg, err = roundHalfUpDiv(value, big.NewInt(positive)); err != nil {
				return fmt.Errorf("inventory: average cost for product %s: %w", productID, err)
			}
		}
		s := formatScaledInt(avg, costExp)
		result.AvgCost = &s
		return nil
	})
	return result, err
}

func getProduct(ctx context.Context, q *store.Queries, tenantID, productID uuid.UUID) (store.Product, error) {
	product, err := q.GetProduct(ctx, store.GetProductParams{TenantID: tenantID, ID: productID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Product{}, ErrProductNotFound
	}
	if err != nil {
		return store.Product{}, fmt.Errorf("inventory: get product: %w", err)
	}
	return product, nil
}

// ExpiringFilter scopes ListExpiringBatches.
type ExpiringFilter struct {
	// WithinDays is how many days ahead to look; 0 lists lots that expire today
	// or already expired.
	WithinDays int32
	LocationID *uuid.UUID
	// ExcludeExpired leaves out the lots that already expired.
	ExcludeExpired bool
	// Limit is 50 when zero.
	Limit  int32
	Offset int32
}

// ExpiringBatch is the stock of a lot, at one location, that expired or is about
// to.
type ExpiringBatch struct {
	BatchID uuid.UUID
	LotCode string
	// ExpiresOn is a YYYY-MM-DD calendar day.
	ExpiresOn string
	// DaysLeft is negative once the lot has expired.
	DaysLeft     int32
	ProductID    uuid.UUID
	ProductName  string
	BaseUnit     string
	LocationID   uuid.UUID
	LocationName string
	Quantity     string
}

// ExpiringPage is a page of expiring lots with the total that match the filter.
type ExpiringPage struct {
	Items []ExpiringBatch
	Total int64
}

// ListExpiringBatches returns the lots with stock that already expired or expire
// within filter.WithinDays, soonest first.
func ListExpiringBatches(ctx context.Context, db database.Beginner, tenantID uuid.UUID, filter ExpiringFilter) (ExpiringPage, error) {
	if filter.WithinDays < 0 || filter.WithinDays > maxExpiringDays {
		return ExpiringPage{}, &ValidationError{Field: "within_days", Message: fmt.Sprintf("must be between 0 and %d", maxExpiringDays)}
	}
	if filter.LocationID != nil && *filter.LocationID == uuid.Nil {
		return ExpiringPage{}, &ValidationError{Field: "location_id", Message: "must be a valid UUID"}
	}
	limit := filter.Limit
	if limit == 0 {
		limit = defaultExpiringLimit
	}
	if limit < 1 || limit > maxExpiringLimit {
		return ExpiringPage{}, &ValidationError{Field: "limit", Message: fmt.Sprintf("must be between 1 and %d", maxExpiringLimit)}
	}
	if filter.Offset < 0 {
		return ExpiringPage{}, &ValidationError{Field: "offset", Message: "must be >= 0"}
	}

	var page ExpiringPage
	err := database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountExpiringBatches(ctx, store.CountExpiringBatchesParams{
			TenantID: tenantID, WithinDays: filter.WithinDays, LocationID: filter.LocationID,
			IncludeExpired: !filter.ExcludeExpired,
		})
		if err != nil {
			return fmt.Errorf("inventory: count expiring lots: %w", err)
		}
		rows, err := q.ListExpiringBatches(ctx, store.ListExpiringBatchesParams{
			TenantID: tenantID, WithinDays: filter.WithinDays, LocationID: filter.LocationID,
			IncludeExpired: !filter.ExcludeExpired, RowLimit: limit, RowOffset: filter.Offset,
		})
		if err != nil {
			return fmt.Errorf("inventory: list expiring lots: %w", err)
		}
		batches := make([]ExpiringBatch, len(rows))
		for i, r := range rows {
			qty, err := formatNumeric(r.Quantity, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: format quantity of lot %s: %w", r.BatchID, err)
			}
			batches[i] = ExpiringBatch{
				BatchID:      r.BatchID,
				LotCode:      r.LotCode,
				ExpiresOn:    r.ExpiresOn.Time.Format(time.DateOnly),
				DaysLeft:     r.DaysLeft,
				ProductID:    r.ProductID,
				ProductName:  r.ProductName,
				BaseUnit:     r.BaseUnit,
				LocationID:   r.LocationID,
				LocationName: r.LocationName,
				Quantity:     qty,
			}
		}
		page = ExpiringPage{Items: batches, Total: total}
		return nil
	})
	return page, err
}
