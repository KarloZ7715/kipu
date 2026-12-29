package inventory_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
)

func TestCountWaitsForAConcurrentSale(t *testing.T) {
	pool := appPool(t, 4)
	f := seed(t, pool, false, nil)
	first, err := inventory.CountStock(f.ctx(t), pool, inventory.CountInput{
		ID: uuid.New(), ProductID: f.products[0], CountedMilli: 10_000,
	})
	if err != nil {
		t.Fatalf("count: %v", err)
	}

	sold, release := make(chan struct{}), make(chan struct{})
	saleErr := make(chan error, 1)
	ctx := f.ctx(t)
	var saleVersion uuid.UUID
	go func() {
		saleErr <- database.WithTenant(ctx, pool, f.tenantID, func(tx pgx.Tx) error {
			rows, err := inventory.ApplyMovements(ctx, tx, inventory.Source{Type: inventory.SourceAdjustment},
				[]inventory.Movement{f.movement(0, nil, inventory.MovementAdjustmentOut, -2000)})
			if err == nil {
				saleVersion = rows[0].ID
			}
			close(sold)
			<-release
			return err
		})
	}()
	<-sold

	countCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	countErr := make(chan error, 1)
	go func() {
		_, err := inventory.CountStock(countCtx, pool, inventory.CountInput{
			ID: uuid.New(), ProductID: f.products[0], CountedMilli: 10_000, StockVersion: first.StockVersion,
		})
		countErr <- err
	}()
	select {
	case err := <-countErr:
		t.Fatalf("count did not wait for the sale: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-saleErr; err != nil {
		t.Fatalf("sale: %v", err)
	}

	var stale *inventory.StockVersionConflictError
	if err := <-countErr; !errors.As(err, &stale) {
		t.Fatalf("count error = %v, want a version conflict", err)
	}
	if stale.CurrentQtyMilli != 8000 || stale.StockVersion == nil || *stale.StockVersion != saleVersion {
		t.Errorf("conflict = %d at %v, want 8000 at %s", stale.CurrentQtyMilli, stale.StockVersion, saleVersion)
	}
	f.requireBalance(t, pool, 0, nil, 8000)
}

func TestConcurrentRepeatsAreAppliedOnce(t *testing.T) {
	const workers = 4
	pool := appPool(t, workers)
	f := seed(t, pool, false, nil)

	adjustment := inventory.AdjustmentInput{
		ID: uuid.New(), ProductID: f.products[0], Type: inventory.MovementAdjustmentIn,
		QtyMilli: 3000, ReasonCode: inventory.ReasonCountError,
	}
	for _, err := range race(workers, func(int) error {
		_, err := inventory.AdjustStock(f.ctx(t), pool, adjustment)
		return err
	}) {
		if err != nil {
			t.Errorf("adjust: %v", err)
		}
	}
	f.requireBalance(t, pool, 0, nil, 3000)

	var version *uuid.UUID
	got, err := inventory.AdjustStock(f.ctx(t), pool, adjustment)
	if err != nil || !got.Replayed {
		t.Fatalf("replay = %+v, %v", got, err)
	}
	version = &got.ID
	count := inventory.CountInput{ID: uuid.New(), ProductID: f.products[0], CountedMilli: 1000, StockVersion: version}
	for _, err := range race(workers, func(int) error {
		_, err := inventory.CountStock(f.ctx(t), pool, count)
		return err
	}) {
		if err != nil {
			t.Errorf("count: %v", err)
		}
	}
	f.requireBalance(t, pool, 0, nil, 1000)
}

func TestNegativeStockSinceTheLastCrossing(t *testing.T) {
	pool := appPool(t, 2)
	f := seed(t, pool, true, nil)

	// Each movement commits on its own, so each has its own timestamp.
	move := func(typ inventory.MovementType, qtyMilli int64) time.Time {
		t.Helper()
		rows, err := f.apply(t, pool, f.movement(0, nil, typ, qtyMilli))
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		return rows[0].CreatedAt
	}
	since := func() time.Time {
		t.Helper()
		page, err := inventory.ListNegativeStock(t.Context(), pool, f.tenantID, nil, inventory.Page{})
		if err != nil || len(page.Items) != 1 || page.Items[0].Since == nil {
			t.Fatalf("negative stock = %+v, %v", page, err)
		}
		if page.Items[0].LastPurchase != nil {
			t.Errorf("last purchase = %+v, want none", page.Items[0].LastPurchase)
		}
		return *page.Items[0].Since
	}

	crossed := move(inventory.MovementAdjustmentOut, -1000)
	move(inventory.MovementAdjustmentOut, -1000)
	if got := since(); !got.Equal(crossed) {
		t.Errorf("since = %v, want the first crossing %v", got, crossed)
	}
	move(inventory.MovementAdjustmentIn, 2000)
	crossed = move(inventory.MovementAdjustmentOut, -500)
	if got := since(); !got.Equal(crossed) {
		t.Errorf("since = %v, want the last crossing %v", got, crossed)
	}
}
