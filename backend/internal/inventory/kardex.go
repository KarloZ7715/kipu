package inventory

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// colombiaTZ is America/Bogota, which has no daylight saving time.
var colombiaTZ = time.FixedZone("COT", -5*3600)

const (
	defaultKardexLimit = 50
	maxKardexLimit     = 200
)

// ValidationError reports a query or filter field that breaks a rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "inventory: " + e.Field + ": " + e.Message }

// KardexFilter scopes ListProductMovements.
type KardexFilter struct {
	LocationID   *uuid.UUID
	BatchID      *uuid.UUID
	MovementType *MovementType
	// DateFrom and DateTo are inclusive YYYY-MM-DD calendar days in the
	// business's timezone (currently America/Bogota).
	DateFrom string
	DateTo   string
	Limit    int32
	Offset   int32
	// IncludeCosts must be true only for roles allowed to see costs (owner, admin).
	// Without it the reason of a cost adjustment is left out too.
	IncludeCosts bool
}

// KardexSource identifies the document or operation behind a movement.
type KardexSource struct {
	Type      SourceType
	ID        *uuid.UUID
	Number    *string
	PartyName *string
	// PurchaseID is set for SourcePurchase and SourcePurchaseReversal, whose ID
	// is the reversal's.
	PurchaseID *uuid.UUID
}

// KardexCost holds a movement's unit cost and the average cost around it, for
// roles allowed to see them. The averages are nil on legacy rows without them.
type KardexCost struct {
	UnitCost      string
	AvgCostBefore *string
	AvgCostAfter  *string
}

// KardexMovement is one movement row returned by ListProductMovements.
// It intentionally never exposes the internal sequence number.
type KardexMovement struct {
	ID            uuid.UUID
	CreatedAt     time.Time
	Type          MovementType
	LocationID    uuid.UUID
	LocationName  string
	BatchID       *uuid.UUID
	QuantityDelta string
	BalanceAfter  string
	Reason        *string
	ReasonCode    *string
	CreatedBy     uuid.UUID
	CreatedByName string
	// LotCode and BatchExpiresOn (YYYY-MM-DD) are set when BatchID is.
	LotCode        *string
	BatchExpiresOn *string
	// AuthorizedBy is the supervisor who approved the movement, if any.
	AuthorizedBy     *uuid.UUID
	AuthorizedByName *string
	Source           *KardexSource
	Cost             *KardexCost
}

// KardexBalance is one current stock_balances row for a product.
type KardexBalance struct {
	LocationID   uuid.UUID
	LocationName string
	BatchID      *uuid.UUID
	Quantity     string
	AvgCost      *string
}

// KardexSummary holds aggregate quantities for the filtered movements.
// OpeningBalance and ClosingBalance are nil when filtered by movement type,
// and OpeningBalance is also nil without date_from or prior movements.
type KardexSummary struct {
	TotalIn        string
	TotalOut       string
	OpeningBalance *string
	ClosingBalance *string
}

// KardexPage is a paginated product kardex together with its current balances.
type KardexPage struct {
	ProductID   uuid.UUID
	ProductName string
	BaseUnit    string
	Items       []KardexMovement
	Total       int64
	Summary     KardexSummary
	Balances    []KardexBalance
}

// dayRange converts optional inclusive calendar days (in loc) to half-open
// UTC instants [start, end) using calendar-day addition rather than +24h.
func dayRange(from, to *time.Time, loc *time.Location) (start, end *time.Time) {
	if from != nil {
		s := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc).UTC()
		start = &s
	}
	if to != nil {
		e := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc).UTC()
		end = &e
	}
	return start, end
}

func parseCalendarDate(field, raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return nil, &ValidationError{Field: field, Message: "must be a valid YYYY-MM-DD date"}
	}
	return &t, nil
}

// formatNumeric formats a finite pgtype.Numeric with exactly exp decimal places
// without using floating point.
func formatNumeric(n pgtype.Numeric, exp int32) (string, error) {
	v, err := fromNumeric(n, exp)
	if err != nil {
		return "", err
	}
	return formatScaledInt(v, exp), nil
}

// formatOptionalCost formats a unit cost, or returns nil when it is NULL.
func formatOptionalCost(n pgtype.Numeric) (*string, error) {
	if !n.Valid {
		return nil, nil
	}
	s, err := formatNumeric(n, costExp)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func formatScaledInt(v int64, exp int32) string {
	neg := v < 0
	u := new(big.Int).SetInt64(v)
	if neg {
		u.Neg(u)
	}
	scale := new(big.Int).Exp(bigTen, big.NewInt(int64(exp)), nil)
	whole, frac := new(big.Int).QuoRem(u, scale, new(big.Int))
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	b.WriteString(whole.String())
	if exp > 0 {
		b.WriteByte('.')
		fs := frac.String()
		for i := len(fs); i < int(exp); i++ {
			b.WriteByte('0')
		}
		b.WriteString(fs)
	}
	return b.String()
}

// ListProductMovements returns a product's kardex ordered newest-first by seq,
// along with the product's unfiltered current stock balances. Costs are
// populated only when filter.IncludeCosts is true.
func ListProductMovements(
	ctx context.Context,
	db database.Beginner,
	tenantID, productID uuid.UUID,
	filter KardexFilter,
) (KardexPage, error) {
	if filter.LocationID != nil && *filter.LocationID == uuid.Nil {
		return KardexPage{}, &ValidationError{Field: "location_id", Message: "must be a valid UUID"}
	}
	if filter.BatchID != nil && *filter.BatchID == uuid.Nil {
		return KardexPage{}, &ValidationError{Field: "batch_id", Message: "must be a valid UUID"}
	}
	var movType *string
	if filter.MovementType != nil {
		if !validMovementType(*filter.MovementType) {
			return KardexPage{}, &ValidationError{Field: "type", Message: "unknown movement type"}
		}
		s := string(*filter.MovementType)
		movType = &s
	}

	fromDay, err := parseCalendarDate("date_from", filter.DateFrom)
	if err != nil {
		return KardexPage{}, err
	}
	toDay, err := parseCalendarDate("date_to", filter.DateTo)
	if err != nil {
		return KardexPage{}, err
	}
	if fromDay != nil && toDay != nil && fromDay.After(*toDay) {
		return KardexPage{}, &ValidationError{Field: "date_from", Message: "must not be after date_to"}
	}
	createdFrom, createdTo := dayRange(fromDay, toDay, colombiaTZ)

	limit := filter.Limit
	if limit == 0 {
		limit = defaultKardexLimit
	}
	if limit < 1 || limit > maxKardexLimit {
		return KardexPage{}, &ValidationError{
			Field:   "limit",
			Message: fmt.Sprintf("must be between 1 and %d", maxKardexLimit),
		}
	}
	if filter.Offset < 0 {
		return KardexPage{}, &ValidationError{Field: "offset", Message: "must be >= 0"}
	}

	var page KardexPage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)

		prod, err := getProduct(ctx, q, tenantID, productID)
		if err != nil {
			return err
		}

		rows, err := q.ListProductMovements(ctx, store.ListProductMovementsParams{
			TenantID:     tenantID,
			ProductID:    productID,
			LocationID:   filter.LocationID,
			BatchID:      filter.BatchID,
			MovementType: movType,
			CreatedFrom:  createdFrom,
			CreatedTo:    createdTo,
			RowLimit:     limit,
			RowOffset:    filter.Offset,
		})
		if err != nil {
			return fmt.Errorf("inventory: list product movements: %w", err)
		}

		sumRow, err := q.SummarizeProductMovements(ctx, store.SummarizeProductMovementsParams{
			TenantID:     tenantID,
			ProductID:    productID,
			LocationID:   filter.LocationID,
			BatchID:      filter.BatchID,
			MovementType: movType,
			CreatedFrom:  createdFrom,
			CreatedTo:    createdTo,
		})
		if err != nil {
			return fmt.Errorf("inventory: summarize product movements: %w", err)
		}

		totalIn, err := formatNumeric(sumRow.TotalIn, qtyExp)
		if err != nil {
			return fmt.Errorf("inventory: format summary total_in: %w", err)
		}
		totalOut, err := formatNumeric(sumRow.TotalOut, qtyExp)
		if err != nil {
			return fmt.Errorf("inventory: format summary total_out: %w", err)
		}
		summary := KardexSummary{
			TotalIn:  totalIn,
			TotalOut: totalOut,
		}
		if filter.MovementType == nil {
			closing, err := formatNumeric(sumRow.ClosingBalance, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: format summary closing_balance: %w", err)
			}
			summary.ClosingBalance = &closing
			if fromDay != nil && sumRow.PriorCount > 0 {
				opening, err := formatNumeric(sumRow.OpeningBalance, qtyExp)
				if err != nil {
					return fmt.Errorf("inventory: format summary opening_balance: %w", err)
				}
				summary.OpeningBalance = &opening
			}
		}

		balRows, err := q.ListProductStockBalancesWithLocation(ctx, store.ListProductStockBalancesWithLocationParams{
			TenantID:  tenantID,
			ProductID: productID,
		})
		if err != nil {
			return fmt.Errorf("inventory: list product balances: %w", err)
		}

		items := make([]KardexMovement, len(rows))
		for i, r := range rows {
			qtyDelta, err := formatNumeric(r.QuantityDelta, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: format quantity_delta %s: %w", r.ID, err)
			}
			balAfter, err := formatNumeric(r.BalanceAfter, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: format balance_after %s: %w", r.ID, err)
			}

			item := KardexMovement{
				ID:            r.ID,
				CreatedAt:     r.CreatedAt,
				Type:          MovementType(r.MovementType),
				LocationID:    r.LocationID,
				LocationName:  r.LocationName,
				BatchID:       r.BatchID,
				QuantityDelta: qtyDelta,
				BalanceAfter:  balAfter,
				Reason:        r.Reason,
				ReasonCode:    r.ReasonCode,
				CreatedBy:     r.CreatedBy,
				CreatedByName: r.CreatedByName,

				LotCode:          r.LotCode,
				BatchExpiresOn:   formatDate(r.BatchExpiresOn),
				AuthorizedBy:     r.AuthorizedBy,
				AuthorizedByName: r.AuthorizedByName,
			}
			if r.SourceType != nil {
				item.Source = &KardexSource{
					Type:       SourceType(*r.SourceType),
					ID:         r.SourceID,
					Number:     r.PurchaseInvoiceNumber,
					PartyName:  r.PurchaseSupplierName,
					PurchaseID: r.PurchaseID,
				}
			}
			// The reason of a cost correction may state costs.
			if !filter.IncludeCosts && item.Type == MovementCostAdjustment {
				item.Reason = nil
			}
			if filter.IncludeCosts {
				unitCost, err := formatNumeric(r.UnitCost, costExp)
				if err != nil {
					return fmt.Errorf("inventory: format unit_cost %s: %w", r.ID, err)
				}
				avgBefore, err := formatOptionalCost(r.AvgCostBefore)
				if err != nil {
					return fmt.Errorf("inventory: format avg_cost_before %s: %w", r.ID, err)
				}
				avgAfter, err := formatOptionalCost(r.AvgCostAfter)
				if err != nil {
					return fmt.Errorf("inventory: format avg_cost_after %s: %w", r.ID, err)
				}
				item.Cost = &KardexCost{
					UnitCost:      unitCost,
					AvgCostBefore: avgBefore,
					AvgCostAfter:  avgAfter,
				}
			}
			items[i] = item
		}

		balances := make([]KardexBalance, len(balRows))
		for i, b := range balRows {
			qty, err := formatNumeric(b.Quantity, qtyExp)
			if err != nil {
				return fmt.Errorf("inventory: format balance quantity %s: %w", b.ID, err)
			}
			kb := KardexBalance{
				LocationID:   b.LocationID,
				LocationName: b.LocationName,
				BatchID:      b.BatchID,
				Quantity:     qty,
			}
			if filter.IncludeCosts {
				avg, err := formatNumeric(b.AvgCost, costExp)
				if err != nil {
					return fmt.Errorf("inventory: format balance avg_cost %s: %w", b.ID, err)
				}
				kb.AvgCost = &avg
			}
			balances[i] = kb
		}

		page = KardexPage{
			ProductID:   prod.ID,
			ProductName: prod.Name,
			BaseUnit:    prod.BaseUnit,
			Items:       items,
			Total:       sumRow.Total,
			Summary:     summary,
			Balances:    balances,
		}
		return nil
	})
	return page, err
}
