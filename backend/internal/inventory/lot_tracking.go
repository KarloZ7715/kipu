package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const (
	// ModuleLots is the tenants.enabled_modules entry for lots and expiry dates.
	ModuleLots = "lots"

	// lotAssignmentReason is shown to users in the kardex.
	lotAssignmentReason = "Activación del control por lotes"

	// lotTrackingLockTimeout bounds how long ConfigureLotTracking waits for the
	// sales of its product to finish.
	lotTrackingLockTimeout = "5s"
)

var (
	// ErrLotsModuleDisabled is returned when turning lot tracking on in a tenant
	// without the lots module.
	ErrLotsModuleDisabled = errors.New("inventory: the lots module is not enabled")
	// ErrActiveBatchStockExists is returned when turning lot tracking off while
	// lots still have stock.
	ErrActiveBatchStockExists = errors.New("inventory: product still has stock in lots")
	// ErrProductBusy is returned when other operations kept the product locked
	// for too long. Nothing changed, and the caller can try again.
	ErrProductBusy = errors.New("inventory: product is in use by other operations")
)

// LocationStock is a product's stock without a lot at one location.
type LocationStock struct {
	LocationID uuid.UUID
	QtyMilli   int64
}

// NegativeStockBlocksLotTrackingError is returned when turning lot tracking on
// while some locations have negative stock, which no lot can hold.
type NegativeStockBlocksLotTrackingError struct {
	Locations []LocationStock
}

func (e *NegativeStockBlocksLotTrackingError) Error() string {
	return fmt.Sprintf("inventory: %d location(s) have negative stock", len(e.Locations))
}

// LotAssignmentMismatchError is returned when the assignments do not add up to
// the stock of each location.
type LotAssignmentMismatchError struct {
	// Unbatched is the current stock to assign, by location.
	Unbatched []LocationStock
}

func (e *LotAssignmentMismatchError) Error() string {
	return "inventory: lot assignments must add up to the stock of each location"
}

// LotAssignment puts part of a location's existing stock into a lot. The lot may
// have expired: its stock exists, and is blocked from sale from then on.
type LotAssignment struct {
	LocationID uuid.UUID
	LotCode    string
	ExpiresOn  time.Time
	// QtyMilli is positive, in thousandths of the product's base unit.
	QtyMilli int64
}

// LotTrackingInput is how a product's lots are to be tracked.
type LotTrackingInput struct {
	RequiresLot bool
	// IsMedicine requires RequiresLot.
	IsMedicine bool
	// Assignments must cover the whole stock when turning lot tracking on, and
	// be empty otherwise.
	Assignments []LotAssignment
}

// LotTrackingResult is how a product's lots are tracked after a change.
type LotTrackingResult struct {
	ProductID   uuid.UUID
	RequiresLot bool
	IsMedicine  bool
}

// normalize validates in and returns its assignments with normalized lot codes,
// in lot code order.
func (in LotTrackingInput) normalize() ([]LotAssignment, error) {
	if in.IsMedicine && !in.RequiresLot {
		return nil, &ValidationError{Field: "requires_lot", Message: "a medicine must be tracked by lot"}
	}
	assignments := slices.Clone(in.Assignments)
	for i := range assignments {
		a := &assignments[i]
		field := fmt.Sprintf("assignments[%d].", i)
		code, err := NormalizeLotCode(a.LotCode)
		expiryProblem := checkExpiresOn(a.ExpiresOn)
		var invalid *ValidationError
		switch {
		case errors.As(err, &invalid):
			return nil, &ValidationError{Field: field + invalid.Field, Message: invalid.Message}
		case a.LocationID == uuid.Nil:
			return nil, &ValidationError{Field: field + "location_id", Message: "must not be the nil UUID"}
		case expiryProblem != "":
			return nil, &ValidationError{Field: field + "expires_on", Message: expiryProblem}
		case a.QtyMilli <= 0 || a.QtyMilli > maxQtyMilli:
			return nil, &ValidationError{Field: field + "quantity", Message: "must be positive and in range"}
		}
		a.LotCode = code
	}
	slices.SortStableFunc(assignments, func(a, b LotAssignment) int { return cmp.Compare(a.LotCode, b.LotCode) })
	return assignments, nil
}

// ConfigureLotTracking changes whether a product of the principal's tenant is
// tracked by lot, and whether it is a medicine.
//
// Turning it on needs the lots module (ErrLotsModuleDisabled) and moves all
// existing stock into the given lots at its current average cost
// (*LotAssignmentMismatchError, *NegativeStockBlocksLotTrackingError). Turning
// it off needs every lot to be empty (ErrActiveBatchStockExists). Either way it
// waits for the product's sales in progress, up to a limit (ErrProductBusy).
func ConfigureLotTracking(ctx context.Context, db database.Beginner, productID uuid.UUID, in LotTrackingInput) (LotTrackingResult, error) {
	principal, err := requirePrincipal(ctx)
	if err != nil {
		return LotTrackingResult{}, err
	}
	assignments, err := in.normalize()
	if err != nil {
		return LotTrackingResult{}, err
	}

	var result LotTrackingResult
	err = database.WithTenant(ctx, db, principal.TenantID, func(tx pgx.Tx) error {
		// Sales share the product's lock, so a steady stream of them can keep this
		// waiting forever. lock_timeout only limits the wait for each of them;
		// statement_timeout limits the total.
		if _, err := tx.Exec(ctx, "SELECT set_config('lock_timeout', $1, true), set_config('statement_timeout', $1, true)",
			lotTrackingLockTimeout); err != nil {
			return fmt.Errorf("inventory: set lock timeout: %w", err)
		}
		q := store.New(tx)
		product, err := q.LockProductForLotTracking(ctx, store.LockProductForLotTrackingParams{TenantID: principal.TenantID, ID: productID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProductNotFound
		}
		if timedOut(err) {
			return ErrProductBusy
		}
		if err != nil {
			return fmt.Errorf("inventory: lock product: %w", err)
		}

		turningOn := in.RequiresLot && !product.RequiresLot
		if !turningOn && len(assignments) > 0 {
			return &ValidationError{Field: "assignments", Message: "only apply when turning lot tracking on"}
		}
		if in.RequiresLot != product.RequiresLot {
			rows, err := q.LockAllProductBalances(ctx, store.LockAllProductBalancesParams{TenantID: principal.TenantID, ProductID: productID})
			if err != nil {
				return fmt.Errorf("inventory: lock product balances: %w", err)
			}
			balances := make([]*balance, len(rows))
			for i, row := range rows {
				if balances[i], err = balanceFromStore(row); err != nil {
					return err
				}
			}
			if turningOn {
				err = assignLots(ctx, tx, principal.TenantID, productID, balances, assignments)
			} else if slices.ContainsFunc(balances, func(b *balance) bool { return b.batchID != nil && b.qtyMilli > 0 }) {
				err = ErrActiveBatchStockExists
			}
			if err != nil {
				return err
			}
		}

		// Last, because the database rejects the change while there is stock on
		// the wrong side of it.
		updated, err := q.UpdateProductLotFlags(ctx, store.UpdateProductLotFlagsParams{
			TenantID: principal.TenantID, ID: productID, RequiresLot: in.RequiresLot, IsMedicine: in.IsMedicine,
		})
		if err != nil {
			return fmt.Errorf("inventory: update lot tracking: %w", err)
		}
		result = LotTrackingResult{ProductID: updated.ID, RequiresLot: updated.RequiresLot, IsMedicine: updated.IsMedicine}
		return nil
	})
	return result, err
}

// RequireLotsModule returns ErrLotsModuleDisabled unless the tenant has the lots
// module. tx must be scoped to tenantID.
func RequireLotsModule(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	enabled, err := store.New(tx).TenantHasModule(ctx, store.TenantHasModuleParams{TenantID: tenantID, Module: ModuleLots})
	if err != nil {
		return fmt.Errorf("inventory: check lots module: %w", err)
	}
	if !enabled {
		return ErrLotsModuleDisabled
	}
	return nil
}

// timedOut reports whether err is lock_timeout (lock_not_available) or
// statement_timeout (query_canceled) ending a statement.
func timedOut(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "57014")
}

// assignLots moves all stock without a lot into lots. balances are all of the
// product's, locked, and assignments are in lot code order.
func assignLots(ctx context.Context, tx pgx.Tx, tenantID, productID uuid.UUID, balances []*balance, assignments []LotAssignment) error {
	if err := RequireLotsModule(ctx, tx, tenantID); err != nil {
		return err
	}

	var negative, unbatched []LocationStock
	unassigned := make(map[uuid.UUID]int64)
	costs := make(map[uuid.UUID]int64)
	for _, b := range balances {
		if b.batchID != nil || b.qtyMilli == 0 {
			continue
		}
		stock := LocationStock{LocationID: b.locationID, QtyMilli: b.qtyMilli}
		if b.qtyMilli < 0 {
			negative = append(negative, stock)
			continue
		}
		unbatched = append(unbatched, stock)
		unassigned[b.locationID] = b.qtyMilli
		costs[b.locationID] = b.avgMicros
	}
	if len(negative) > 0 {
		return &NegativeStockBlocksLotTrackingError{Locations: negative}
	}
	for _, a := range assignments {
		// Also rejects locations without stock, which have nothing to assign.
		if unassigned[a.LocationID] < a.QtyMilli {
			return &LotAssignmentMismatchError{Unbatched: unbatched}
		}
		unassigned[a.LocationID] -= a.QtyMilli
	}
	for _, left := range unassigned {
		if left != 0 {
			return &LotAssignmentMismatchError{Unbatched: unbatched}
		}
	}

	reason := lotAssignmentReason
	movements := make([]Movement, 0, len(unbatched)+len(assignments))
	for _, stock := range unbatched {
		movements = append(movements, Movement{
			LocationID: stock.LocationID, ProductID: productID, Type: MovementAdjustmentOut,
			QtyMilli: -stock.QtyMilli, UnitCostMicros: costs[stock.LocationID], Reason: &reason,
		})
	}
	for _, a := range assignments {
		batch, err := GetOrCreateBatch(ctx, tx, productID, a.LotCode, a.ExpiresOn)
		if err != nil {
			return err
		}
		movements = append(movements, Movement{
			LocationID: a.LocationID, ProductID: productID, BatchID: &batch.ID, Type: MovementAdjustmentIn,
			QtyMilli: a.QtyMilli, UnitCostMicros: costs[a.LocationID], Reason: &reason,
		})
	}
	_, err := ApplyMovements(ctx, tx, Source{Type: SourceLotAssignment}, movements)
	return err
}
