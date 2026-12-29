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

var (
	// ErrCountIDConflict is returned when a count with the same ID but other
	// content exists.
	ErrCountIDConflict = errors.New("inventory: count ID already used")
	// ErrStockVersionConflict matches *StockVersionConflictError with errors.Is.
	ErrStockVersionConflict = errors.New("inventory: stock changed since it was read")
)

// StockVersionConflictError is returned when the stock of a balance changed
// after the user read it, so the count may not reflect that change.
type StockVersionConflictError struct {
	CurrentQtyMilli int64
	// StockVersion is the current one, nil without movements.
	StockVersion *uuid.UUID
}

func (e *StockVersionConflictError) Error() string {
	return fmt.Sprintf("%v: now %s", ErrStockVersionConflict, FormatQuantity(e.CurrentQtyMilli))
}

func (e *StockVersionConflictError) Unwrap() error { return ErrStockVersionConflict }

// CountInput is what a user physically counted of one balance.
type CountInput struct {
	// ID is chosen by the client, so a repeated request is not applied twice.
	ID        uuid.UUID
	ProductID uuid.UUID
	// LocationID may be nil in a tenant with a single location.
	LocationID *uuid.UUID
	// BatchID is required for a lot-tracked product and nil for any other.
	BatchID *uuid.UUID
	// CountedMilli is zero or more, in thousandths of the product's base unit.
	CountedMilli int64
	// StockVersion is the version read with the quantity the user compared
	// against: the ID of the balance's latest movement that changed its
	// quantity, or nil when it had none.
	StockVersion *uuid.UUID
	Note         *string
}

// StockCount is a recorded physical count. Every role that can count reads it,
// so it has no costs.
type StockCount struct {
	ID         uuid.UUID
	ProductID  uuid.UUID
	LocationID uuid.UUID
	BatchID    *uuid.UUID

	SystemMilli  int64
	CountedMilli int64
	// MovementID is the adjustment that applied the difference, nil without one.
	MovementID *uuid.UUID
	Note       *string
	CreatedBy  uuid.UUID
	CreatedAt  time.Time
}

// DifferenceMilli is what the count added to the stock, negative when less was
// found.
func (c StockCount) DifferenceMilli() int64 { return c.CountedMilli - c.SystemMilli }

// CountResult is a count together with the balance's version after it.
type CountResult struct {
	StockCount
	StockVersion *uuid.UUID
	// Replayed reports that an earlier identical request recorded it.
	Replayed bool
}

// CountStock records a physical count and adjusts the balance to it. Inactive
// products can be counted, to clear what is left of them.
//
// It returns *StockVersionConflictError when the stock changed after the user
// read it, and ErrBatchExpired for a shortage in an expired lot, which only
// DisposeBatch takes out. Repeating a request returns the recorded count; the
// same ID with other content returns ErrCountIDConflict.
func CountStock(ctx context.Context, db database.Beginner, in CountInput) (CountResult, error) {
	principal, err := requireStockStaff(ctx)
	if err != nil {
		return CountResult{}, err
	}
	switch {
	case in.ID == uuid.Nil:
		return CountResult{}, &ValidationError{Field: "id", Message: "must not be the nil UUID"}
	case in.ProductID == uuid.Nil:
		return CountResult{}, &ValidationError{Field: "product_id", Message: "must not be the nil UUID"}
	case in.BatchID != nil && *in.BatchID == uuid.Nil:
		return CountResult{}, &ValidationError{Field: "batch_id", Message: "must not be the nil UUID"}
	case in.CountedMilli < 0 || in.CountedMilli > maxQtyMilli:
		return CountResult{}, &ValidationError{Field: "counted_quantity", Message: "must be zero or more and in range"}
	}
	if in.Note, err = cleanNote(in.Note); err != nil {
		return CountResult{}, err
	}
	locationID, err := ResolveLocation(ctx, db, principal.TenantID, in.LocationID)
	if err != nil {
		return CountResult{}, err
	}

	var result CountResult
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		l := ledger{q: store.New(tx), principal: principal, source: Source{Type: SourceCount, ID: &in.ID}}
		rules, err := lockProductRules(ctx, l.q, principal.TenantID, []uuid.UUID{in.ProductID})
		if err != nil {
			return err
		}
		// replay fills result when the count is already recorded.
		replay := func() (bool, error) {
			recorded, err := l.q.GetStockCount(ctx, store.GetStockCountParams{TenantID: principal.TenantID, ID: in.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, fmt.Errorf("inventory: find count: %w", err)
			}
			count, err := stockCount(recorded)
			if err != nil {
				return false, err
			}
			same := count.ProductID == in.ProductID && count.LocationID == locationID &&
				equalPtr(count.BatchID, in.BatchID) && count.CountedMilli == in.CountedMilli &&
				equalPtr(recorded.StockVersion, in.StockVersion) &&
				equalPtr(count.Note, in.Note) && count.CreatedBy == principal.UserID
			if !same {
				return false, ErrCountIDConflict
			}
			// Without a movement the version stayed the one the request named.
			result = CountResult{StockCount: count, StockVersion: recorded.StockVersion, Replayed: true}
			if count.MovementID != nil {
				result.StockVersion = count.MovementID
			}
			return true, nil
		}
		// Before the lot rule, which may have changed since the count was recorded.
		if done, err := replay(); done || err != nil {
			return err
		}
		if err := checkBatchRule(rules[in.ProductID], l.source.Type, in.BatchID); err != nil {
			return err
		}
		var expired bool
		if in.BatchID != nil {
			batch, err := getProductBatch(ctx, l.q, principal.TenantID, in.ProductID, *in.BatchID)
			if err != nil {
				return err
			}
			expired = batch.IsExpired
		}
		b, err := l.ensureAndLock(ctx, locationID, in.ProductID, in.BatchID)
		if err != nil {
			return err
		}

		// Again after the balance lock, for a repeat that ran concurrently.
		if done, err := replay(); done || err != nil {
			return err
		}

		// A new statement after the balance lock, so it sees every movement
		// committed before it.
		version, err := latestStockVersion(ctx, l.q, principal.TenantID, b)
		if err != nil {
			return err
		}
		if !equalPtr(version, in.StockVersion) {
			return &StockVersionConflictError{CurrentQtyMilli: b.qtyMilli, StockVersion: version}
		}
		delta := in.CountedMilli - b.qtyMilli
		if delta > maxQtyMilli {
			return &ValidationError{Field: "counted_quantity", Message: "differs from the stock beyond the supported range"}
		}
		if expired && delta < 0 {
			return ErrBatchExpired
		}

		row, err := l.q.CreateStockCount(ctx, store.CreateStockCountParams{
			TenantID: principal.TenantID, ID: in.ID, LocationID: locationID, ProductID: in.ProductID, BatchID: in.BatchID,
			SystemQuantity:  toNumeric(b.qtyMilli, qtyExp),
			CountedQuantity: toNumeric(in.CountedMilli, qtyExp),
			StockVersion:    in.StockVersion,
			Note:            in.Note,
			CreatedBy:       principal.UserID,
		})
		if violates(err, "stock_counts_pkey") {
			return ErrCountIDConflict
		}
		if err != nil {
			return fmt.Errorf("inventory: create count: %w", err)
		}

		result = CountResult{
			StockCount: StockCount{
				ID: row.ID, ProductID: row.ProductID, LocationID: row.LocationID, BatchID: row.BatchID,
				SystemMilli: b.qtyMilli, CountedMilli: in.CountedMilli,
				Note: row.Note, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt,
			},
			StockVersion: version,
		}
		if delta == 0 {
			return nil
		}
		typ := MovementAdjustmentIn
		if delta < 0 {
			typ = MovementAdjustmentOut
		}
		movement, err := l.record(ctx, b, entry{
			typ: typ, qtyMilli: delta, reason: in.Note, reasonCode: ptrTo(string(ReasonCountError)),
		})
		if err != nil {
			return err
		}
		result.MovementID, result.StockVersion = &movement.ID, &movement.ID
		return l.save(ctx, b)
	})
	if err != nil {
		return CountResult{}, err
	}
	return result, nil
}

// latestStockVersion returns the version of a locked balance.
func latestStockVersion(ctx context.Context, q *store.Queries, tenantID uuid.UUID, b *balance) (*uuid.UUID, error) {
	id, err := q.LatestStockVersion(ctx, store.LatestStockVersionParams{
		TenantID: tenantID, ProductID: b.productID, LocationID: b.locationID, BatchID: b.batchID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inventory: read stock version: %w", err)
	}
	return &id, nil
}

func stockCount(r store.GetStockCountRow) (StockCount, error) {
	system, err := fromNumeric(r.SystemQuantity, qtyExp)
	if err != nil {
		return StockCount{}, fmt.Errorf("inventory: read count %s: %w", r.ID, err)
	}
	counted, err := fromNumeric(r.CountedQuantity, qtyExp)
	if err != nil {
		return StockCount{}, fmt.Errorf("inventory: read count %s: %w", r.ID, err)
	}
	return StockCount{
		ID: r.ID, ProductID: r.ProductID, LocationID: r.LocationID, BatchID: r.BatchID,
		SystemMilli: system, CountedMilli: counted, MovementID: r.MovementID,
		Note: r.Note, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
	}, nil
}

// CountFilter scopes ListStockCounts.
type CountFilter struct {
	LocationID      *uuid.UUID
	OnlyDifferences bool
	Page
}

// ListedStockCount is a count with the names it refers to.
type ListedStockCount struct {
	StockCount
	ProductName   string
	BaseUnit      string
	LocationName  string
	LotCode       *string
	CreatedByName string
}

// StockCountPage is a page of counts with the total that match the filter.
type StockCountPage struct {
	Items []ListedStockCount
	Total int64
}

// ListStockCounts returns the recorded counts, newest first.
func ListStockCounts(ctx context.Context, db database.Beginner, tenantID uuid.UUID, filter CountFilter) (StockCountPage, error) {
	limit, err := filter.check(filter.LocationID)
	if err != nil {
		return StockCountPage{}, err
	}
	var page StockCountPage
	err = database.WithTenant(ctx, db, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		total, err := q.CountStockCounts(ctx, store.CountStockCountsParams{
			TenantID: tenantID, LocationID: filter.LocationID, OnlyDifferences: filter.OnlyDifferences,
		})
		if err != nil {
			return fmt.Errorf("inventory: count stock counts: %w", err)
		}
		rows, err := q.ListStockCounts(ctx, store.ListStockCountsParams{
			TenantID: tenantID, LocationID: filter.LocationID, OnlyDifferences: filter.OnlyDifferences,
			RowLimit: limit, RowOffset: filter.Offset,
		})
		if err != nil {
			return fmt.Errorf("inventory: list stock counts: %w", err)
		}
		items := make([]ListedStockCount, len(rows))
		for i, r := range rows {
			count, err := stockCount(store.GetStockCountRow{
				TenantID: r.TenantID, ID: r.ID, LocationID: r.LocationID, ProductID: r.ProductID, BatchID: r.BatchID,
				SystemQuantity: r.SystemQuantity, CountedQuantity: r.CountedQuantity, Note: r.Note,
				CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, MovementID: r.MovementID,
			})
			if err != nil {
				return err
			}
			items[i] = ListedStockCount{
				StockCount: count, ProductName: r.ProductName, BaseUnit: r.BaseUnit,
				LocationName: r.LocationName, LotCode: r.LotCode, CreatedByName: r.CreatedByName,
			}
		}
		page = StockCountPage{Items: items, Total: total}
		return nil
	})
	return page, err
}
