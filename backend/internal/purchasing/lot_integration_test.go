package purchasing_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/purchasing"
)

// Concurrent retries of one purchase post it once. Each attempt names its own
// lot, so a lot left behind by a losing attempt would show.
func TestConcurrentDuplicatePurchaseCreatesOneLot(t *testing.T) {
	const workers = 6
	s := newShop(t, appPool(t), 1)
	if _, err := inventory.ConfigureLotTracking(s.as(auth.RoleOwner), s.db, s.products[0], inventory.LotTrackingInput{RequiresLot: true}); err != nil {
		t.Fatal(err)
	}
	var expiresOn string
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT (business_date(now()) + 30)::text").Scan(&expiresOn)
	})

	id := uuid.New()
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lot := fmt.Sprintf("LOT-%d", w)
			_, err := purchasing.ReceivePurchase(s.as(auth.RoleWarehouse), s.db, purchasing.PurchaseInput{
				ID: &id, SupplierID: s.supplierID, PurchasedOn: "2026-12-20",
				Items: []purchasing.PurchaseItemInput{{
					PresentationID: s.presentations[0], Quantity: "1", UnitCostCents: 10_000,
					LotCode: &lot, ExpiresOn: &expiresOn,
				}},
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	posted := 0
	for err := range errs {
		var conflict *purchasing.ConflictError
		switch {
		case err == nil:
			posted++
		case !errors.As(err, &conflict) || conflict.Field != "id":
			t.Errorf("ReceivePurchase() error = %v, want a conflict on id", err)
		}
	}
	if posted != 1 {
		t.Fatalf("posted %d purchases, want 1", posted)
	}
	for _, table := range []string{"purchases", "inventory_batches", "inventory_movements"} {
		if n := s.count(table); n != 1 {
			t.Errorf("%s has %d rows, want 1", table, n)
		}
	}
}
