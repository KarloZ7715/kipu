package sales_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/purchasing"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

type salesFixture struct {
	pool       *pgxpool.Pool
	ctx        context.Context
	tenantID   uuid.UUID
	ownerID    uuid.UUID
	locationID uuid.UUID
	registerID uuid.UUID
	sessionID  uuid.UUID
	supplierID uuid.UUID
}

func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}
	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedSalesFixture(t *testing.T, pool *pgxpool.Pool, taxRegime string, enableLots bool) *salesFixture {
	t.Helper()
	ctx := t.Context()

	docNum := fmt.Sprintf("90%07d", uuid.New().ID()%9_000_000+1_000_000)
	dv, _ := fiscal.CheckDigit(docNum)
	created, err := signup.CreateBusiness(ctx, pool, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType:      "nit",
			DocumentNumber:    docNum,
			VerificationDigit: &dv,
			LegalName:         "Kipu Sales Test SAS",
			TaxRegime:         taxRegime,
		},
		OwnerName:  "Owner Test",
		OwnerEmail: fmt.Sprintf("owner-%s@example.com", uuid.New().String()[:8]),
	})
	if err != nil {
		t.Fatalf("signup.CreateBusiness: %v", err)
	}

	if enableLots {
		if _, err := signup.SetModule(ctx, pool, created.TenantID, inventory.ModuleLots, true); err != nil {
			t.Fatalf("enable lots module: %v", err)
		}
	}

	ctx = auth.WithPrincipal(ctx, auth.Principal{
		TenantID: created.TenantID,
		UserID:   created.OwnerID,
		Role:     auth.RoleOwner,
	})

	regs, err := cash.ListRegisters(ctx, pool, created.TenantID)
	if err != nil || len(regs) == 0 {
		t.Fatalf("ListRegisters: regs=%+v err=%v", regs, err)
	}
	locationID := regs[0].LocationID
	registerID := regs[0].ID

	reg, err := cash.OpenSession(ctx, pool, registerID, 10_000_000)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if reg.SessionID == nil {
		t.Fatalf("expected open session")
	}

	sup, err := purchasing.CreateSupplier(ctx, pool, created.TenantID, purchasing.SupplierInput{
		Name: "Proveedor Uno",
	})
	if err != nil {
		t.Fatalf("CreateSupplier: %v", err)
	}

	return &salesFixture{
		pool:       pool,
		ctx:        ctx,
		tenantID:   created.TenantID,
		ownerID:    created.OwnerID,
		locationID: locationID,
		registerID: registerID,
		sessionID:  *reg.SessionID,
		supplierID: sup.ID,
	}
}

func (f *salesFixture) createProductAndPresentation(
	t *testing.T,
	name string,
	priceCents int64,
	priceIncludesTax bool,
	taxType string,
	taxRateNumeric pgtype.Numeric,
	factorNumeric pgtype.Numeric,
	requiresLot bool,
) (productID, presID uuid.UUID) {
	t.Helper()
	err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		prod, err := q.CreateProduct(f.ctx, store.CreateProductParams{
			TenantID:    f.tenantID,
			Name:        name,
			BaseUnit:    "unit",
			MinStock:    num(0, -3),
			RequiresLot: requiresLot,
		})
		if err != nil {
			return err
		}
		pres, err := q.CreatePresentation(f.ctx, store.CreatePresentationParams{
			TenantID:         f.tenantID,
			ProductID:        prod.ID,
			Name:             "Unidad",
			ConversionFactor: factorNumeric,
			SalePriceCents:   priceCents,
			PriceIncludesTax: priceIncludesTax,
			TaxType:          taxType,
			TaxRate:          taxRateNumeric,
		})
		if err != nil {
			return err
		}
		productID = prod.ID
		presID = pres.ID
		return nil
	})
	if err != nil {
		t.Fatalf("createProductAndPresentation(%s): %v", name, err)
	}
	return productID, presID
}

func (f *salesFixture) addStock(t *testing.T, productID uuid.UUID, batchID *uuid.UUID, qtyMilli, unitCostMicros int64) {
	t.Helper()
	err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := inventory.ApplyMovements(f.ctx, tx, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.Movement{
			{
				LocationID:     f.locationID,
				ProductID:      productID,
				BatchID:        batchID,
				Type:           inventory.MovementInitialStock,
				QtyMilli:       qtyMilli,
				UnitCostMicros: &unitCostMicros,
			},
		})
		return err
	})
	if err != nil {
		t.Fatalf("addStock: %v", err)
	}
}

func (f *salesFixture) createBatch(t *testing.T, productID uuid.UUID, lotCode string, expiresOn time.Time) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.EnsureInventoryBatch(f.ctx, store.EnsureInventoryBatchParams{
			TenantID:  f.tenantID,
			ProductID: productID,
			LotCode:   lotCode,
			ExpiresOn: pgtype.Date{Time: expiresOn, Valid: true},
			CreatedBy: f.ownerID,
		}); err != nil {
			return err
		}
		b, err := q.GetInventoryBatchByLot(f.ctx, store.GetInventoryBatchByLotParams{
			TenantID:  f.tenantID,
			ProductID: productID,
			LotCode:   lotCode,
		})
		if err != nil {
			return err
		}
		id = b.ID
		return nil
	})
	if err != nil {
		t.Fatalf("createBatch(%s): %v", lotCode, err)
	}
	return id
}

func (f *salesFixture) closeSession(t *testing.T) {
	t.Helper()
	err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `
			UPDATE cash_register_sessions
			SET closed_at = now(), closed_by = $3, expected_cash_cents = opening_cash_cents,
			    counted_cash_cents = opening_cash_cents, discrepancy_cents = 0
			WHERE tenant_id = $1 AND id = $2`,
			f.tenantID, f.sessionID, f.ownerID,
		)
		return err
	})
	if err != nil {
		t.Fatalf("closeSession: %v", err)
	}
}

func (f *salesFixture) stockQtyMilli(t *testing.T, productID uuid.UUID) int64 {
	t.Helper()
	var total int64
	err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		rows, err := store.New(tx).ListProductStockBalancesWithLocation(f.ctx, store.ListProductStockBalancesWithLocationParams{
			TenantID:  f.tenantID,
			ProductID: productID,
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			// quantity is NUMERIC(14,3)
			v := new(big.Int).Set(r.Quantity.Int)
			shift := int64(r.Quantity.Exp) + 3
			if shift > 0 {
				v.Mul(v, new(big.Int).Exp(big.NewInt(10), big.NewInt(shift), nil))
			} else if shift < 0 {
				v.Quo(v, new(big.Int).Exp(big.NewInt(10), big.NewInt(-shift), nil))
			}
			total += v.Int64()
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stockQtyMilli: %v", err)
	}
	return total
}

func num(val int64, exp int32) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(val), Exp: exp, Valid: true}
}

func int64Ptr(v int64) *int64 { return &v }

func TestCreateSaleIdempotencyAndSessionClose(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "responsable_iva", false)

	prodID, presID := f.createProductAndPresentation(t, "Cafe", 1_000_000, true, "iva_19", num(1900, -2), num(1000, -3), false)
	f.addStock(t, prodID, nil, 10_000, 6_000_000_000) // 10 units @ $6,000 COP

	clientID := uuid.New()
	in := sales.CreateSaleInput{
		ClientSaleID: clientID,
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "2"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentCash, AmountCents: 2_000_000, TenderedCents: int64Ptr(2_000_000)}},
	}

	first, created, err := sales.CreateSale(f.ctx, pool, in)
	if err != nil || !created {
		t.Fatalf("CreateSale #1 = (created=%v, err=%v), want created=true", created, err)
	}
	if first.SaleNumber != 1 || first.TotalCents != 2_000_000 || len(first.Items) != 1 || first.Items[0].CogsCents != 1_200_000 {
		t.Fatalf("unexpected sale #1: %+v", first)
	}

	// Replay with equivalent normalized quantity ("2.000" == "2").
	replayIn := in
	replayIn.Items = []sales.SaleItemInput{{PresentationID: presID, Quantity: "2.000"}}
	replay, created, err := sales.CreateSale(f.ctx, pool, replayIn)
	if err != nil || created {
		t.Fatalf("CreateSale replay = (created=%v, err=%v), want created=false", created, err)
	}
	if replay.ID != first.ID || replay.SaleNumber != first.SaleNumber {
		t.Fatalf("replay ID/number mismatch: got (%s, %d), want (%s, %d)", replay.ID, replay.SaleNumber, first.ID, first.SaleNumber)
	}

	// Conflicting payload with same client_sale_id -> ErrIdempotencyConflict.
	conflictIn := in
	conflictIn.Items = []sales.SaleItemInput{{PresentationID: presID, Quantity: "3"}}
	conflictIn.Payments = []sales.PaymentInput{{Method: pos.PaymentCash, AmountCents: 3_000_000, TenderedCents: int64Ptr(3_000_000)}}
	if _, _, err := sales.CreateSale(f.ctx, pool, conflictIn); !errors.Is(err, sales.ErrIdempotencyConflict) {
		t.Fatalf("conflicting replay err = %v, want ErrIdempotencyConflict", err)
	}

	// Stock must have been deducted only once (10 - 2 = 8).
	if got := f.stockQtyMilli(t, prodID); got != 8_000 {
		t.Fatalf("stock after replay = %d, want 8000", got)
	}

	// Close the cash session: replay MUST still succeed, conflict MUST still return 409,
	// and a brand-new sale MUST fail with ErrSessionClosed!
	f.closeSession(t)

	afterClose, created, err := sales.CreateSale(f.ctx, pool, in)
	if err != nil || created || afterClose.ID != first.ID {
		t.Fatalf("replay after close = (id=%s, created=%v, err=%v), want existing sale", afterClose.ID, created, err)
	}
	if _, _, err := sales.CreateSale(f.ctx, pool, conflictIn); !errors.Is(err, sales.ErrIdempotencyConflict) {
		t.Fatalf("conflict after close err = %v, want ErrIdempotencyConflict", err)
	}
	newSaleIn := in
	newSaleIn.ClientSaleID = uuid.New()
	if _, _, err := sales.CreateSale(f.ctx, pool, newSaleIn); !errors.Is(err, sales.ErrSessionClosed) {
		t.Fatalf("new sale on closed session err = %v, want ErrSessionClosed", err)
	}
}

func TestCreateSaleConcurrentIdempotencyRace(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", false)

	prodID, presID := f.createProductAndPresentation(t, "Arroz", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, prodID, nil, 50_000, 3_000_000_000)

	const goroutines = 10
	clientID := uuid.New()
	in := sales.CreateSaleInput{
		ClientSaleID: clientID,
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 500_000}},
	}

	var (
		wg           sync.WaitGroup
		createdCount atomic.Int32
		replayCount  atomic.Int32
		saleIDs      sync.Map
		errs         = make(chan error, goroutines)
	)
	start := make(chan struct{})
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			d, created, err := sales.CreateSale(f.ctx, pool, in)
			if err != nil {
				errs <- err
				return
			}
			saleIDs.Store(d.ID, true)
			if created {
				createdCount.Add(1)
			} else {
				replayCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent CreateSale error: %v", err)
	}
	if createdCount.Load() != 1 || replayCount.Load() != goroutines-1 {
		t.Fatalf("created=%d replay=%d, want 1 and %d", createdCount.Load(), replayCount.Load(), goroutines-1)
	}
	var distinct int
	saleIDs.Range(func(_, _ any) bool { distinct++; return true })
	if distinct != 1 {
		t.Fatalf("distinct sale IDs = %d, want 1", distinct)
	}
	if got := f.stockQtyMilli(t, prodID); got != 49_000 {
		t.Fatalf("stock = %d, want 49000 (deducted once)", got)
	}

	// Next distinct sale must get sale_number == 2 (zero gaps!).
	nextIn := in
	nextIn.ClientSaleID = uuid.New()
	second, created, err := sales.CreateSale(f.ctx, pool, nextIn)
	if err != nil || !created {
		t.Fatalf("second sale = (created=%v, err=%v)", created, err)
	}
	if second.SaleNumber != 2 {
		t.Fatalf("second sale_number = %d, want 2 (no gap)", second.SaleNumber)
	}
}

func TestCreateSaleConcurrentWithPurchases(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", false)

	prodID, presID := f.createProductAndPresentation(t, "Aceite", 1_000_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, prodID, nil, 100_000, 4_000_000_000) // 100 units @ $4,000 COP

	today := fiscal.DateOf(time.Now()).Time.Format(time.DateOnly)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		saleIDs []uuid.UUID
		errs    = make(chan error, 16)
		start   = make(chan struct{})
	)

	for i := range 6 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			d, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
				ClientSaleID: uuid.New(),
				SessionID:    f.sessionID,
				Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "2"}},
				Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 2_000_000}},
			})
			if err != nil {
				errs <- fmt.Errorf("sale %d: %w", idx, err)
				return
			}
			mu.Lock()
			saleIDs = append(saleIDs, d.ID)
			mu.Unlock()
		}(i)
	}
	for i := range 4 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, err := purchasing.ReceivePurchase(f.ctx, pool, purchasing.PurchaseInput{
				SupplierID:  f.supplierID,
				LocationID:  &f.locationID,
				PurchasedOn: today,
				Items: []purchasing.PurchaseItemInput{{
					PresentationID: presID,
					Quantity:       "5",
					UnitCostCents:  int64(500_000 + idx*100_000),
				}},
			})
			if err != nil {
				errs <- fmt.Errorf("purchase %d: %w", idx, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent error: %v", err)
	}

	// Verify every sale allocation's cogs_cents matches the exact locked balance
	// average recorded on its kardex movement at that seq.
	err := database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		for _, sid := range saleIDs {
			var mismatches int
			if err := tx.QueryRow(f.ctx, `
				SELECT count(*)
				FROM sale_items i
				JOIN sale_item_allocations a ON a.tenant_id = i.tenant_id AND a.sale_item_id = i.id
				JOIN inventory_movements m ON m.tenant_id = a.tenant_id AND m.id = a.movement_id
				WHERE i.tenant_id = $1 AND i.sale_id = $2
				  AND (
				      m.unit_cost <> m.avg_cost_before
				      OR m.unit_cost <> m.avg_cost_after
				      OR a.cogs_cents <> round(a.base_quantity * m.unit_cost * 100)
				  )`, f.tenantID, sid).Scan(&mismatches); err != nil {
				return err
			}
			if mismatches != 0 {
				return fmt.Errorf("sale %s had %d COGS/movement mismatches", sid, mismatches)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify COGS against locked movements: %v", err)
	}
}

func TestCreateSaleLotsFEFOAndExpired(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", true)

	prodID, presID := f.createProductAndPresentation(t, "Ibuprofeno", 100_000, true, "excluido", num(0, -2), num(1000, -3), true)
	today := fiscal.DateOf(time.Now()).Time
	expiredBatch := f.createBatch(t, prodID, "LOT-EXP", today.AddDate(0, 0, -5))
	soonBatch := f.createBatch(t, prodID, "LOT-SOON", today.AddDate(0, 1, 0))
	laterBatch := f.createBatch(t, prodID, "LOT-LATER", today.AddDate(0, 6, 0))

	f.addStock(t, prodID, &expiredBatch, 10_000, 400_000_000) // 10 expired @ $400
	f.addStock(t, prodID, &soonBatch, 10_000, 500_000_000)    // 10 @ $500
	f.addStock(t, prodID, &laterBatch, 20_000, 700_000_000)   // 20 @ $700

	// 1. Auto FEFO: sell 15 -> 10 from soonBatch + 5 from laterBatch.
	fefoSale, created, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "15"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 1_500_000}},
	})
	if err != nil || !created {
		t.Fatalf("FEFO sale = (created=%v, err=%v)", created, err)
	}
	allocs := fefoSale.Items[0].Allocations
	if len(allocs) != 2 {
		t.Fatalf("len(allocations) = %d, want 2", len(allocs))
	}
	// Expected COGS: 10 * 50000 + 5 * 70000 = 500000 + 350000 = 850000 cents.
	if fefoSale.Items[0].CogsCents != 850_000 {
		t.Fatalf("FEFO item cogs = %d, want 850000", fefoSale.Items[0].CogsCents)
	}

	// 2. Manual pick from laterBatch (3 units).
	manualSale, created, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items: []sales.SaleItemInput{{
			PresentationID: presID,
			Quantity:       "3",
			Picks:          []sales.BatchPickInput{{BatchID: laterBatch, Quantity: "3"}},
		}},
		Payments: []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 300_000}},
	})
	if err != nil || !created {
		t.Fatalf("manual pick sale = (created=%v, err=%v)", created, err)
	}
	if len(manualSale.Items[0].Allocations) != 1 || *manualSale.Items[0].Allocations[0].BatchID != laterBatch || manualSale.Items[0].CogsCents != 210_000 {
		t.Fatalf("manual pick allocations = %+v, cogs=%d", manualSale.Items[0].Allocations, manualSale.Items[0].CogsCents)
	}

	// 3. Explicit pick of expired lot -> ErrBatchExpired.
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items: []sales.SaleItemInput{{
			PresentationID: presID,
			Quantity:       "1",
			Picks:          []sales.BatchPickInput{{BatchID: expiredBatch, Quantity: "1"}},
		}},
		Payments: []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 100_000}},
	})
	if !errors.Is(err, inventory.ErrBatchExpired) {
		t.Fatalf("expired pick err = %v, want ErrBatchExpired", err)
	}
}

func TestCreateSaleRollbackOnError(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", false)

	prod1, pres1 := f.createProductAndPresentation(t, "Prod1", 100_000, true, "excluido", num(0, -2), num(1000, -3), false)
	prod2, pres2 := f.createProductAndPresentation(t, "Prod2", 100_000, true, "excluido", num(0, -2), num(1000, -3), false)
	if err := database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE products SET allow_negative_stock = false WHERE tenant_id = $1 AND id = $2`, f.tenantID, prod2)
		return err
	}); err != nil {
		t.Fatalf("disable negative stock on prod2: %v", err)
	}
	f.addStock(t, prod1, nil, 10_000, 500_000_000)
	f.addStock(t, prod2, nil, 1_000, 500_000_000) // only 1 available

	// Line 2 requests 5 -> must roll back everything (including line 1 stock & sale_number).
	_, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items: []sales.SaleItemInput{
			{PresentationID: pres1, Quantity: "2"},
			{PresentationID: pres2, Quantity: "5"},
		},
		Payments: []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 700_000}},
	})
	if !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}

	if got := f.stockQtyMilli(t, prod1); got != 10_000 {
		t.Fatalf("prod1 stock = %d, want 10000 (rolled back)", got)
	}

	// Next valid sale must get sale_number == 1 (no number consumed by failed tx).
	okSale, created, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: pres1, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 100_000}},
	})
	if err != nil || !created || okSale.SaleNumber != 1 {
		t.Fatalf("first valid sale after rollback = (num=%d, created=%v, err=%v), want sale_number=1", okSale.SaleNumber, created, err)
	}
}

func TestCreateSaleFiscalProfileAndTaxRegimes(t *testing.T) {
	pool := openTestPool(t)

	// 1. Newly created responsable_iva business starts in invoicing_obligation='unknown'.
	fResp := seedSalesFixture(t, pool, "responsable_iva", false)
	pIva, presIva := fResp.createProductAndPresentation(t, "Gaseosa", 119_000, true, "iva_19", num(1900, -2), num(1000, -3), false)
	pExento, presExento := fResp.createProductAndPresentation(t, "Huevos", 100_000, false, "exento", num(0, -2), num(1000, -3), false)
	pExcluido, presExcluido := fResp.createProductAndPresentation(t, "Tomate", 50_000, false, "excluido", num(0, -2), num(1000, -3), false)
	fResp.addStock(t, pIva, nil, 10_000, 500_000_000)
	fResp.addStock(t, pExento, nil, 10_000, 500_000_000)
	fResp.addStock(t, pExcluido, nil, 10_000, 200_000_000)

	occ := time.Now().UTC().Add(-2 * time.Minute)
	var expectedProfileID uuid.UUID
	if err := database.WithTenant(fResp.ctx, pool, fResp.tenantID, func(tx pgx.Tx) error {
		prof, err := fiscal.ProfileOn(fResp.ctx, tx, fResp.tenantID, fiscal.DateOf(occ))
		if err != nil {
			return err
		}
		if prof.InvoicingObligation != "unknown" {
			return fmt.Errorf("expected invoicing_obligation='unknown', got %q", prof.InvoicingObligation)
		}
		expectedProfileID = prof.ID
		return nil
	}); err != nil {
		t.Fatalf("ProfileOn: %v", err)
	}

	sResp, created, err := sales.CreateSale(fResp.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    fResp.sessionID,
		OccurredAt:   &occ,
		Items: []sales.SaleItemInput{
			{PresentationID: presIva, Quantity: "1"},
			{PresentationID: presExento, Quantity: "1"},
			{PresentationID: presExcluido, Quantity: "1"},
		},
		Payments: []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 269_000}},
	})
	if err != nil || !created {
		t.Fatalf("responsable_iva sale = (created=%v, err=%v)", created, err)
	}
	if sResp.FiscalProfileID != expectedProfileID {
		t.Fatalf("fiscal_profile_id = %s, want %s", sResp.FiscalProfileID, expectedProfileID)
	}
	if len(sResp.Items[0].Taxes) != 1 || sResp.Items[0].Taxes[0].TaxCode != "iva" || sResp.Items[0].Taxes[0].AmountCents != 19_000 {
		t.Fatalf("iva_19 taxes = %+v", sResp.Items[0].Taxes)
	}
	if sResp.Items[1].TaxType != "exento" || len(sResp.Items[1].Taxes) != 1 || sResp.Items[1].Taxes[0].TaxCode != "iva" || sResp.Items[1].Taxes[0].AmountCents != 0 {
		t.Fatalf("exento taxes = %+v, want 1 IVA 0%% row", sResp.Items[1].Taxes)
	}
	if sResp.Items[2].TaxType != "excluido" || len(sResp.Items[2].Taxes) != 0 {
		t.Fatalf("excluido taxes = %+v, want 0 rows", sResp.Items[2].Taxes)
	}

	// 2. no_responsable tenant: NO IVA rows even on iva_19 and exento.
	fNo := seedSalesFixture(t, pool, "no_responsable", false)
	pNo, presNo := fNo.createProductAndPresentation(t, "Gaseosa", 119_000, true, "iva_19", num(1900, -2), num(1000, -3), false)
	fNo.addStock(t, pNo, nil, 10_000, 500_000_000)

	sNo, _, err := sales.CreateSale(fNo.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    fNo.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presNo, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 119_000}},
	})
	if err != nil {
		t.Fatalf("no_responsable sale err = %v", err)
	}
	if sNo.TaxTotalCents != 0 || len(sNo.Items[0].Taxes) != 0 {
		t.Fatalf("no_responsable sale had taxes: tax_total=%d, taxes=%+v", sNo.TaxTotalCents, sNo.Items[0].Taxes)
	}
}

func TestCreateSaleFuturePriceAndCostChangesImmutable(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", false)

	prodID, presID := f.createProductAndPresentation(t, "Leche", 400_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, prodID, nil, 10_000, 2_500_000_000) // $2,500 cost

	orig, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "2"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 800_000}},
	})
	if err != nil {
		t.Fatalf("CreateSale: %v", err)
	}

	// Change catalog price and receive a purchase at a much higher cost.
	err = database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE product_presentations SET sale_price_cents = 999900 WHERE tenant_id = $1 AND id = $2`, f.tenantID, presID)
		return err
	})
	if err != nil {
		t.Fatalf("update price: %v", err)
	}
	today := fiscal.DateOf(time.Now()).Time.Format(time.DateOnly)
	if _, err := purchasing.ReceivePurchase(f.ctx, pool, purchasing.PurchaseInput{
		SupplierID:  f.supplierID,
		LocationID:  &f.locationID,
		PurchasedOn: today,
		Items:       []purchasing.PurchaseItemInput{{PresentationID: presID, Quantity: "10", UnitCostCents: 900_000}},
	}); err != nil {
		t.Fatalf("ReceivePurchase: %v", err)
	}

	reloaded, err := sales.GetSale(f.ctx, pool, f.tenantID, orig.ID, nil)
	if err != nil {
		t.Fatalf("GetSale: %v", err)
	}
	if reloaded.TotalCents != 800_000 || reloaded.Items[0].ListPriceCents != 400_000 || reloaded.Items[0].CogsCents != 500_000 {
		t.Fatalf("past sale mutated! got total=%d price=%d cogs=%d", reloaded.TotalCents, reloaded.Items[0].ListPriceCents, reloaded.Items[0].CogsCents)
	}
}

func TestCreateSaleMixedPaymentsCashRoundingAndCredit(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", false)

	prodID, presID := f.createProductAndPresentation(t, "Pan", 123_200, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, prodID, nil, 10_000, 500_000_000)

	// Total = 123,200 cents ($1,232). Pay 20,000 via Nequi -> 103,200 due in cash ->
	// rounds to $1,000 (100,000) with rounding = -3,200? Wait: $50 COP = 5,000 cents!
	// 103,200 % 5,000 = 3,200 >= 2,500 -> rounds UP by +1,800 to 105,000!
	sale1, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments: []sales.PaymentInput{
			{Method: pos.PaymentNequi, AmountCents: 20_000},
			{Method: pos.PaymentCash, AmountCents: 105_000, TenderedCents: int64Ptr(200_000)},
		},
	})
	if err != nil {
		t.Fatalf("mixed payment sale err = %v", err)
	}
	if sale1.CashRoundingCents != 1_800 {
		t.Fatalf("cash_rounding_cents = %d, want 1800", sale1.CashRoundingCents)
	}
	var cashPay sales.SalePaymentDetail
	for _, p := range sale1.Payments {
		if p.Method == "cash" {
			cashPay = p
		}
	}
	if cashPay.TenderedCents == nil || *cashPay.TenderedCents != 200_000 || cashPay.ChangeCents == nil || *cashPay.ChangeCents != 95_000 {
		t.Fatalf("cash payment = %+v, want tendered=200000 change=95000", cashPay)
	}

	// Mismatched payment -> ErrPaymentMismatch.
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 120_000}},
	})
	if !errors.Is(err, sales.ErrPaymentMismatch) {
		t.Fatalf("mismatched payment err = %v, want ErrPaymentMismatch", err)
	}

	// Credit payment without customer_id -> ValidationError.
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentOnAccount, AmountCents: 123_200}},
	})
	var ve *sales.ValidationError
	if !errors.As(err, &ve) || ve.Field != "customer_id" {
		t.Fatalf("credit without customer err = %v, want ValidationError(customer_id)", err)
	}

	// Create customer, succeed on_account, then suppress customer and verify ErrCustomerNotFound.
	var custID uuid.UUID
	err = database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		docType := "cc"
		docNum := "1012345678"
		name := "Cliente Credito"
		c, err := store.New(tx).CreateCustomer(f.ctx, store.CreateCustomerParams{
			TenantID:       f.tenantID,
			DocumentType:   &docType,
			DocumentNumber: &docNum,
			Name:           &name,
			DataBasis:      "legal_obligation",
			DataPurpose:    "facturacion",
			CreatedBy:      f.ownerID,
		})
		if err != nil {
			return err
		}
		custID = c.ID
		return nil
	})
	if err != nil {
		t.Fatalf("CreateCustomer: %v", err)
	}

	creditSale, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		CustomerID:   &custID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentOnAccount, AmountCents: 123_200}},
	})
	if err != nil || creditSale.CustomerID == nil || *creditSale.CustomerID != custID {
		t.Fatalf("credit sale = (%+v, %v)", creditSale, err)
	}

	// Suppress customer -> new sale for that customer returns ErrCustomerNotFound.
	err = database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `
			UPDATE customers
			SET document_type = NULL, document_number = NULL, name = NULL,
			    email = NULL, phone = NULL, address = NULL, suppressed_at = now()
			WHERE tenant_id = $1 AND id = $2`, f.tenantID, custID)
		return err
	})
	if err != nil {
		t.Fatalf("suppress customer: %v", err)
	}

	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		CustomerID:   &custID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentOnAccount, AmountCents: 123_200}},
	})
	if !errors.Is(err, sales.ErrCustomerNotFound) {
		t.Fatalf("suppressed customer err = %v, want ErrCustomerNotFound", err)
	}
}

func TestCreateSaleReplayAfterOccurredAtWindowExpires(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, string(pos.TaxRegimeNoResponsable), false)

	prodID, presID := f.createProductAndPresentation(
		t, "Cafe Viejo", 100_000, true, "excluido", num(0, -3), num(1_000, -3), false,
	)
	f.addStock(t, prodID, nil, 10_000, 50_000_000)

	// Commit with occurred_at right at the edge of the 30-day window, then wait
	// for it to age past 30 days and replay identically.
	occ := time.Now().UTC().Add(-30*24*time.Hour + 2*time.Second)
	in := sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		OccurredAt:   &occ,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 100_000}},
	}
	created, isNew, err := sales.CreateSale(f.ctx, pool, in)
	if err != nil || !isNew {
		t.Fatalf("CreateSale near boundary = (%v, %v)", isNew, err)
	}

	time.Sleep(2500 * time.Millisecond)

	replayed, isNew, err := sales.CreateSale(f.ctx, pool, in)
	if err != nil || isNew {
		t.Fatalf("replay after 30d window = (%v, %v), want (false, nil)", isNew, err)
	}
	if replayed.ID != created.ID {
		t.Fatalf("replayed ID = %s, want %s", replayed.ID, created.ID)
	}

	// A brand-new sale with the same expired occurred_at must still be rejected.
	in.ClientSaleID = uuid.New()
	_, _, err = sales.CreateSale(f.ctx, pool, in)
	var ve *sales.ValidationError
	if !errors.As(err, &ve) || ve.Field != "occurred_at" {
		t.Fatalf("new sale with expired occurred_at err = %v, want ValidationError(occurred_at)", err)
	}
}

func TestCreateSaleLineDiscountOverflowAndMaxMoneyCap(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, string(pos.TaxRegimeNoResponsable), false)

	prodID, presID := f.createProductAndPresentation(
		t, "Descuento Test", 100_000, true, "excluido", num(0, -3), num(1_000, -3), false,
	)
	f.addStock(t, prodID, nil, 10_000, 50_000_000)

	// 1. Line discount > gross -> ValidationError on items[0].discount_cents (not body.discount_cents).
	_, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1", DiscountCents: 100_001}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 100_000}},
	})
	var ve *sales.ValidationError
	if !errors.As(err, &ve) || ve.Field != "items[0].discount_cents" {
		t.Fatalf("line discount overflow err = %v, want ValidationError(items[0].discount_cents)", err)
	}

	// 2. Sale-level discount > net total -> ErrDiscountTooLarge.
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID:  uuid.New(),
		SessionID:     f.sessionID,
		DiscountCents: 100_001,
		Items:         []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:      []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 1}},
	})
	if !errors.Is(err, sales.ErrDiscountTooLarge) {
		t.Fatalf("sale discount overflow err = %v, want ErrDiscountTooLarge", err)
	}

	// 3. Overflow cases (line > int64, sum > int64, total > MaxMoneyCents) -> ValidationError (422), never 500.
	hugeProdID, hugePresID := f.createProductAndPresentation(
		t, "Lujo", sales.MaxMoneyCents, true, "excluido", num(0, -3), num(1_000, -3), false,
	)
	f.addStock(t, hugeProdID, nil, 10_000_000, 1_000_000)

	// 3a. Single line overflows int64 (9e15 * 2000).
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: hugePresID, Quantity: "2000"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 1}},
	})
	if !errors.As(err, &ve) || ve.Field != "items[0].quantity" {
		t.Fatalf("single line overflow err = %v, want ValidationError(items[0].quantity)", err)
	}

	// 3b. Sum of lines overflows int64 (2 * 9e15 * 1000).
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items: []sales.SaleItemInput{
			{PresentationID: hugePresID, Quantity: "1000"},
			{PresentationID: hugePresID, Quantity: "1000"},
		},
		Payments: []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 1}},
	})
	if !errors.As(err, &ve) || ve.Field != "items" {
		t.Fatalf("sum overflow err = %v, want ValidationError(items)", err)
	}

	// 3c. Total exceeds MaxMoneyCents (2 units @ MaxMoneyCents).
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: hugePresID, Quantity: "2"}},
		Payments: []sales.PaymentInput{
			{Method: pos.PaymentNequi, AmountCents: sales.MaxMoneyCents},
			{Method: pos.PaymentDebitCard, AmountCents: sales.MaxMoneyCents},
		},
	})
	if !errors.As(err, &ve) || ve.Field != "items" {
		t.Fatalf("total > MaxMoneyCents err = %v, want ValidationError(items)", err)
	}

	// 3d. Negative stock balance exceeding NUMERIC(14,3) -> ValidationError (422), never 500.
	var negPresID uuid.UUID
	allowNeg := true
	err = database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		prod, err := q.CreateProduct(f.ctx, store.CreateProductParams{
			TenantID:           f.tenantID,
			Name:               "Negativo Extremo",
			BaseUnit:           "unit",
			MinStock:           num(0, -3),
			AllowNegativeStock: &allowNeg,
		})
		if err != nil {
			return err
		}
		pres, err := q.CreatePresentation(f.ctx, store.CreatePresentationParams{
			TenantID:         f.tenantID,
			ProductID:        prod.ID,
			Name:             "Unidad",
			ConversionFactor: num(1_000, -3),
			SalePriceCents:   0,
			PriceIncludesTax: true,
			TaxType:          "excluido",
			TaxRate:          num(0, -3),
		})
		if err != nil {
			return err
		}
		negPresID = pres.ID
		return nil
	})
	if err != nil {
		t.Fatalf("create allow_negative_stock product: %v", err)
	}
	// First sale takes balance to -60,000,000,000.000; second tries -120,000,000,000 (out of NUMERIC(14,3)).
	if _, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: negPresID, Quantity: "60000000000"}},
		Payments:     nil,
	}); err != nil {
		t.Fatalf("first negative-stock sale: %v", err)
	}
	_, _, err = sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: negPresID, Quantity: "60000000000"}},
		Payments:     nil,
	})
	if !errors.As(err, &ve) || ve.Field != "items" {
		t.Fatalf("negative stock range overflow err = %v, want ValidationError(items)", err)
	}
}

func TestCreateSaleDeterministicChildOrderAcrossCreateReplayAndGet(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, string(pos.TaxRegimeResponsableIVA), true)

	prodID, presID := f.createProductAndPresentation(
		t, "Lotes Multi", 100_000, true, "iva_19", num(19_000, -3), num(1_000, -3), true,
	)

	// Create 4 lots with distinct expiries.
	for i := range 4 {
		exp := time.Date(2028, time.Month(i+1), 15, 0, 0, 0, 0, time.UTC)
		var batchID uuid.UUID
		err := database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
			b, err := inventory.GetOrCreateBatch(f.ctx, tx, prodID, fmt.Sprintf("LOT-%d", i+1), exp)
			if err != nil {
				return err
			}
			batchID = b.ID
			return nil
		})
		if err != nil {
			t.Fatalf("GetOrCreateBatch %d: %v", i, err)
		}
		f.addStock(t, prodID, &batchID, 1_000, int64(40_000_000+i*1_000_000))
	}

	cashTendered := int64(50_000)
	in := sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "4"}},
		Payments: []sales.PaymentInput{
			{Method: pos.PaymentNequi, AmountCents: 50_000},
			{Method: pos.PaymentDaviplata, AmountCents: 75_000},
			{Method: pos.PaymentDebitCard, AmountCents: 100_000},
			{Method: pos.PaymentBankTransfer, AmountCents: 125_000},
			{Method: pos.PaymentCash, AmountCents: 50_000, TenderedCents: &cashTendered},
		},
	}

	created, isNew, err := sales.CreateSale(f.ctx, pool, in)
	if err != nil || !isNew {
		t.Fatalf("CreateSale = (%v, %v)", isNew, err)
	}
	replayed, isNew, err := sales.CreateSale(f.ctx, pool, in)
	if err != nil || isNew {
		t.Fatalf("Replay = (%v, %v)", isNew, err)
	}
	fetched, err := sales.GetSale(f.ctx, pool, f.tenantID, created.ID, nil)
	if err != nil {
		t.Fatalf("GetSale: %v", err)
	}
	if !reflect.DeepEqual(created, replayed) {
		t.Fatalf("201 body differs from 200 replay:\ncreated=%+v\nreplayed=%+v", created, replayed)
	}
	if !reflect.DeepEqual(created, fetched) {
		t.Fatalf("201 body differs from GET /sales/{id}:\ncreated=%+v\nfetched=%+v", created, fetched)
	}
}

func TestCreateSaleConcurrentOverlapAfterPostCommitMutation(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, string(pos.TaxRegimeNoResponsable), false)

	prodID, presID := f.createProductAndPresentation(
		t, "Race Mutate", 100_000, true, "excluido", num(0, -3), num(1_000, -3), false,
	)
	f.addStock(t, prodID, nil, 10_000, 50_000_000)

	// Set owner PIN so request B can stall on ApproveByPIN while holding FOR SHARE on users.
	const ownerPIN = "482910"
	pinHash, err := auth.HashPassword(ownerPIN)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if err := database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		return store.New(tx).SetUserPIN(f.ctx, store.SetUserPINParams{
			TenantID: f.tenantID,
			ID:       f.ownerID,
			PinHash:  &pinHash,
		})
	}); err != nil {
		t.Fatalf("SetUserPIN: %v", err)
	}

	// Hold FOR SHARE on the owner row in another tx so Request B passes the
	// fast-path replay lookup and waits on ApproveByPIN's FOR UPDATE lock, while
	// Request A's FK FOR KEY SHARE on created_by still proceeds.
	holdTx, err := pool.Begin(f.ctx)
	if err != nil {
		t.Fatalf("begin holdTx: %v", err)
	}
	defer func() { _ = holdTx.Rollback(context.Background()) }()
	if _, err := holdTx.Exec(f.ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, f.tenantID.String()); err != nil {
		t.Fatalf("set tenant: %v", err)
	}
	var lockedID uuid.UUID
	if err := holdTx.QueryRow(f.ctx, `SELECT id FROM users WHERE tenant_id = $1 AND id = $2 FOR SHARE`, f.tenantID, f.ownerID).Scan(&lockedID); err != nil {
		t.Fatalf("lock owner row: %v", err)
	}

	clientSaleID := uuid.New()
	reqA := sales.CreateSaleInput{
		ClientSaleID: clientSaleID,
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: presID, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 100_000}},
	}
	reqB := reqA
	reqB.Approval = &sales.SupervisorPIN{UserID: f.ownerID, PIN: ownerPIN}

	type res struct {
		sale  sales.SaleDetail
		isNew bool
		err   error
	}
	chB := make(chan res, 1)
	go func() {
		s, isNew, err := sales.CreateSale(f.ctx, pool, reqB)
		chB <- res{s, isNew, err}
	}()

	// Wait briefly so B passes fast-path lookup and blocks on ApproveByPIN's users lock.
	time.Sleep(150 * time.Millisecond)

	// Commit A (no approval), then deactivate the presentation so B's tx fails if not rechecked.
	saleA, isNewA, err := sales.CreateSale(f.ctx, pool, reqA)
	if err != nil || !isNewA {
		t.Fatalf("reqA = (%v, %v)", isNewA, err)
	}
	if err := database.WithTenant(f.ctx, pool, f.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE product_presentations SET is_active = false WHERE tenant_id = $1 AND id = $2`, f.tenantID, presID)
		return err
	}); err != nil {
		t.Fatalf("deactivate presentation: %v", err)
	}

	// Release lock on users row so B proceeds into its tx and hits ErrPresentationInactive -> recheck -> 200!
	if err := holdTx.Rollback(f.ctx); err != nil {
		t.Fatalf("rollback holdTx: %v", err)
	}

	resB := <-chB
	if resB.err != nil || resB.isNew {
		t.Fatalf("reqB after post-commit presentation deactivation = (isNew=%v, err=%v), want (false, nil)", resB.isNew, resB.err)
	}
	if resB.sale.ID != saleA.ID {
		t.Fatalf("reqB sale ID = %s, want %s", resB.sale.ID, saleA.ID)
	}
}
