package purchasing_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/purchasing"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// These tests connect as kipu_app and are skipped unless KIPU_TEST_DATABASE_URL
// is set. The concurrency tests commit, so each run leaves some test tenants.

const peso = inventory.CostScale

func appPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 12
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func rolledBack(t *testing.T) pgx.Tx {
	t.Helper()
	tx, err := appPool(t).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) })
	return tx
}

func number(units int64) pgtype.Numeric { return pgtype.Numeric{Int: big.NewInt(units), Valid: true} }

// shop is a tenant that allows negative stock, with products sold by the unit.
type shop struct {
	t               *testing.T
	db              database.Beginner
	tenantID        uuid.UUID
	userID          uuid.UUID
	locationID      uuid.UUID
	supplierID      uuid.UUID
	fiscalProfileID uuid.UUID
	registerID      uuid.UUID
	sessionID       uuid.UUID
	products        []uuid.UUID
	presentations   []uuid.UUID
}

func milliNum(v int64) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(v), Exp: -3, Valid: true}
}

func newShop(t *testing.T, db database.Beginner, products int) *shop {
	t.Helper()
	s := &shop{t: t, db: db, tenantID: uuid.New()}
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, s.tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tenants SET allow_negative_stock = true, enabled_modules = '["lots"]' WHERE id = $1`, s.tenantID); err != nil {
			return err
		}
		user, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: s.tenantID, FullName: "Test Owner", Role: "owner", PasswordHash: "not-a-real-hash",
		})
		if err != nil {
			return err
		}
		location, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: s.tenantID, Name: "Main"})
		if err != nil {
			return err
		}
		supplier, err := q.CreateSupplier(ctx, store.CreateSupplierParams{TenantID: s.tenantID, Name: "Andina"})
		if err != nil {
			return err
		}
		profile, err := q.CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
			TenantID:     s.tenantID,
			ValidFrom:    pgtype.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true},
			DocumentType: "nit", DocumentNumber: "900123456", LegalName: "Test Store SAS",
			TaxRegime: "responsable_iva", RutResponsibilities: []string{}, //nolint:misspell // Colombian DIAN enum value
			InvoicingObligation: "unknown", IssuanceMode: "internal",
		})
		if err != nil {
			return err
		}
		register, err := q.CreateCashRegister(ctx, store.CreateCashRegisterParams{
			TenantID: s.tenantID, LocationID: location.ID, Code: "CAJA-1", Name: "Main",
		})
		if err != nil {
			return err
		}
		session, err := q.CreateCashSession(ctx, store.CreateCashSessionParams{
			TenantID: s.tenantID, RegisterID: register.ID, OpenedBy: user.ID,
		})
		if err != nil {
			return err
		}
		s.userID, s.locationID, s.supplierID = user.ID, location.ID, supplier.ID
		s.fiscalProfileID, s.registerID, s.sessionID = profile.ID, register.ID, session.ID
		for i := range products {
			product, err := q.CreateProduct(ctx, store.CreateProductParams{
				TenantID: s.tenantID, Name: fmt.Sprintf("Product %d", i), BaseUnit: "unit", MinStock: number(0),
			})
			if err != nil {
				return err
			}
			presentation, err := q.CreatePresentation(ctx, store.CreatePresentationParams{
				TenantID: s.tenantID, ProductID: product.ID, Name: "Unidad", ConversionFactor: number(1),
				SalePriceCents: 100, PriceIncludesTax: true, TaxType: "excluido", TaxRate: number(0),
			})
			if err != nil {
				return err
			}
			s.products = append(s.products, product.ID)
			s.presentations = append(s.presentations, presentation.ID)
		}
		return nil
	})
	return s
}

func (s *shop) as(role string) context.Context {
	return auth.WithPrincipal(s.t.Context(), auth.Principal{TenantID: s.tenantID, UserID: s.userID, Role: role})
}

func (s *shop) do(db database.Beginner, fn func(ctx context.Context, tx pgx.Tx) error) error {
	ctx := s.as(auth.RoleOwner)
	return database.WithTenant(ctx, db, s.tenantID, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

func (s *shop) must(fn func(ctx context.Context, tx pgx.Tx) error) {
	s.t.Helper()
	if err := s.do(s.db, fn); err != nil {
		s.t.Fatal(err)
	}
}

// line is some units of a product at a cost in pesos.
type line struct {
	product     int
	units, cost int64
}

func (s *shop) receive(invoice string, lines ...line) (purchasing.PurchaseDetail, error) {
	in := purchasing.PurchaseInput{SupplierID: s.supplierID, PurchasedOn: "2026-12-20"}
	if invoice != "" {
		in.SupplierInvoiceNumber = &invoice
	}
	for _, l := range lines {
		in.Items = append(in.Items, purchasing.PurchaseItemInput{
			PresentationID: s.presentations[l.product], Quantity: strconv.FormatInt(l.units, 10), UnitCostCents: l.cost * 100,
		})
	}
	return purchasing.ReceivePurchase(s.as(auth.RoleWarehouse), s.db, in)
}

func (s *shop) mustReceive(lines ...line) uuid.UUID {
	s.t.Helper()
	purchase, err := s.receive("", lines...)
	if err != nil {
		s.t.Fatalf("receive: %v", err)
	}
	return purchase.ID
}

// receiveLot posts a one-line purchase of a lot without ReceivePurchase, so the
// lot can already be expired.
func (s *shop) receiveLot(product int, lotCode string, days, units, cost int64) (purchaseID, lotID uuid.UUID) {
	s.t.Helper()
	purchaseID = uuid.New()
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		var expiresOn time.Time
		if err := tx.QueryRow(ctx, "SELECT business_date(now()) + $1::integer", days).Scan(&expiresOn); err != nil {
			return err
		}
		lot, err := inventory.GetOrCreateBatch(ctx, tx, s.products[product], lotCode, expiresOn)
		if err != nil {
			return err
		}
		lotID = lot.ID
		if _, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
			TenantID: s.tenantID, ID: purchaseID, SupplierID: s.supplierID, LocationID: s.locationID,
			PurchasedOn: pgtype.Date{Time: expiresOn, Valid: true}, FiscalProfileID: s.fiscalProfileID, SubtotalCents: units * cost * 100, TotalCents: units * cost * 100, CreatedBy: s.userID,
		}); err != nil {
			return err
		}
		micros := cost * peso
		movements, err := inventory.ApplyMovements(ctx, tx, inventory.Source{Type: inventory.SourcePurchase, ID: &purchaseID}, []inventory.Movement{{
			LocationID: s.locationID, ProductID: s.products[product], BatchID: &lotID,
			Type: inventory.MovementPurchaseIn, QtyMilli: units * inventory.QtyScale, UnitCostMicros: &micros,
		}})
		if err != nil {
			return err
		}
		_, err = q.CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
			TenantID: s.tenantID, PurchaseID: purchaseID, LineNumber: 1, ProductID: s.products[product],
			PresentationID: s.presentations[product], MovementID: movements[0].ID, Quantity: number(units),
			ConversionFactor: number(1), BaseQuantity: number(units), UnitCostCents: cost * 100,
			BaseUnitCost: number(cost), TaxType: "excluido", TaxRate: number(0), TaxBaseCents: units * cost * 100, LineTotalCents: units * cost * 100,
		})
		return err
	})
	return purchaseID, lotID
}

func (s *shop) sellLines(db database.Beginner, lines ...inventory.SaleLine) error {
	return s.do(db, func(ctx context.Context, tx pgx.Tx) error {
		saleID := uuid.New()
		allocations, err := inventory.SellStock(ctx, tx, saleID, lines)
		if err != nil {
			return err
		}
		q := store.New(tx)
		num, err := q.NextSaleNumber(ctx, s.tenantID)
		if err != nil {
			return err
		}
		if _, err := q.CreateSale(ctx, store.CreateSaleParams{
			TenantID: s.tenantID, ID: saleID, ClientSaleID: uuid.New(), RequestHash: make([]byte, 32),
			SaleNumber: num, LineCount: int32(len(lines)), //nolint:gosec // G115: a handful of lines.
			LocationID: s.locationID, RegisterID: s.registerID, SessionID: s.sessionID,
			FiscalProfileID: s.fiscalProfileID, OccurredAt: time.Now(), CreatedBy: s.userID,
		}); err != nil {
			return err
		}
		presByProd := make(map[uuid.UUID]uuid.UUID, len(s.products))
		for i, pid := range s.products {
			presByProd[pid] = s.presentations[i]
		}
		for i, sl := range lines {
			var itemAllocs []store.CreateSaleItemAllocationParams
			var cogs int64
			for _, a := range allocations {
				if a.Line != i {
					continue
				}
				cents := (a.QtyMilli*a.UnitCostMicros + 5_000_000) / 10_000_000
				cogs += cents
				itemAllocs = append(itemAllocs, store.CreateSaleItemAllocationParams{
					TenantID: s.tenantID, ProductID: sl.ProductID, BatchID: a.BatchID, MovementID: a.MovementID,
					BaseQuantity: milliNum(a.QtyMilli), CogsCents: cents,
				})
			}
			item, err := q.CreateSaleItem(ctx, store.CreateSaleItemParams{
				TenantID: s.tenantID, SaleID: saleID, LineNumber: int32(i + 1), //nolint:gosec // G115: a handful of lines.
				ProductID: sl.ProductID, PresentationID: presByProd[sl.ProductID],
				ProductName: "Product", PresentationName: "Unidad",
				ConversionFactor: number(1), Quantity: milliNum(sl.QtyMilli), BaseQuantity: milliNum(sl.QtyMilli),
				TaxType: "excluido", CogsCents: cogs,
			})
			if err != nil {
				return err
			}
			for _, alloc := range itemAllocs {
				alloc.SaleItemID = item.ID
				if _, err := q.CreateSaleItemAllocation(ctx, alloc); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s *shop) sellIn(db database.Beginner, product int, units int64) error {
	return s.sellLines(db, inventory.SaleLine{
		LocationID: s.locationID, ProductID: s.products[product], QtyMilli: units * inventory.QtyScale,
	})
}

func (s *shop) sell(product int, units int64) {
	s.t.Helper()
	if err := s.sellIn(s.db, product, units); err != nil {
		s.t.Fatalf("sell: %v", err)
	}
}

func (s *shop) reverse(purchaseID uuid.UUID) (purchasing.PurchaseDetail, error) {
	return purchasing.ReversePurchase(s.as(auth.RoleAdmin), s.db, purchaseID, " wrong cost ")
}

func (s *shop) mustReverse(purchaseID uuid.UUID) {
	s.t.Helper()
	if _, err := s.reverse(purchaseID); err != nil {
		s.t.Fatalf("reverse: %v", err)
	}
}

func (s *shop) requireStock(product int, batchID *uuid.UUID, units, avgMicros int64) {
	s.t.Helper()
	var qty, avg int64
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
SELECT (quantity * 1000)::bigint, (avg_cost * 1000000)::bigint FROM stock_balances
WHERE tenant_id = $1 AND product_id = $2 AND batch_id IS NOT DISTINCT FROM $3`,
			s.tenantID, s.products[product], batchID).Scan(&qty, &avg)
	})
	if qty != units*inventory.QtyScale || avg != avgMicros {
		s.t.Fatalf("product %d = (%d, %d), want (%d, %d)", product, qty, avg, units*inventory.QtyScale, avgMicros)
	}
}

// requireCostChain checks that every movement starts at the average cost and
// balance where the one before it ended, that sales leave at that cost, and that
// the last one matches the stock.
func (s *shop) requireCostChain() {
	s.t.Helper()
	var broken int
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
WITH chain AS (
    SELECT m.*,
           lag(avg_cost_after) OVER w AS prev_avg,
           lag(balance_after) OVER w AS prev_balance,
           lead(seq) OVER w IS NULL AS is_last
    FROM inventory_movements AS m
    WHERE tenant_id = $1
    WINDOW w AS (PARTITION BY location_id, product_id, batch_id ORDER BY seq)
)
SELECT count(*) FROM chain AS c
JOIN stock_balances AS sb
    ON sb.tenant_id = c.tenant_id AND sb.location_id = c.location_id AND sb.product_id = c.product_id
   AND sb.batch_id IS NOT DISTINCT FROM c.batch_id
WHERE c.avg_cost_before <> COALESCE(c.prev_avg, c.avg_cost_before)
   OR c.balance_after <> COALESCE(c.prev_balance, 0) + c.quantity_delta
   OR (c.movement_type = 'sale_out' AND c.unit_cost <> COALESCE(c.prev_avg, 0))
   OR (c.is_last AND (c.avg_cost_after <> sb.avg_cost OR c.balance_after <> sb.quantity))`,
			s.tenantID).Scan(&broken)
	})
	if broken != 0 {
		s.t.Fatalf("%d movements break the cost chain", broken)
	}
}

func (s *shop) count(table string) (n int) {
	s.t.Helper()
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", s.tenantID).Scan(&n)
	})
	return n
}

func (s *shop) requireBlocked(purchaseID uuid.UUID, want ...inventory.ReversalBlockerCode) []inventory.ReversalBlocker {
	s.t.Helper()
	plan, err := purchasing.PlanPurchaseReversal(s.as(auth.RoleOwner), s.db, purchaseID)
	if err != nil {
		s.t.Fatalf("plan: %v", err)
	}
	movements := s.count("inventory_movements")
	_, err = s.reverse(purchaseID)
	var blocked *inventory.ReversalBlockedError
	if !errors.Is(err, inventory.ErrReversalBlocked) || !errors.As(err, &blocked) {
		s.t.Fatalf("reverse: error = %v, want *ReversalBlockedError", err)
	}
	for name, blockers := range map[string][]inventory.ReversalBlocker{"plan": plan.Blockers, "reverse": blocked.Blockers} {
		var codes []inventory.ReversalBlockerCode
		for _, b := range blockers {
			codes = append(codes, b.Code)
			wantRemedy := inventory.RemedyCostAdjustment
			if b.Code == inventory.BlockerBatchExpired {
				wantRemedy = inventory.RemedyDisposeBatch
			}
			if b.Remedy != wantRemedy || b.Message == "" || b.LocationID != s.locationID || !slices.Contains(s.products, b.ProductID) {
				s.t.Errorf("%s: blocker = %+v, want remedy %s", name, b, wantRemedy)
			}
		}
		if !slices.Equal(codes, want) {
			s.t.Fatalf("%s: blockers = %v, want %v", name, codes, want)
		}
	}
	if s.count("purchase_reversals") != 0 || s.count("inventory_movements") != movements {
		s.t.Fatal("a blocked reversal left rows behind")
	}
	return blocked.Blockers
}

func TestReversePurchaseWithMistypedCost(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	s.mustReceive(line{0, 10, 100})
	wrong, err := s.receive("FV-1", line{0, 10, 10_000})
	if err != nil {
		t.Fatal(err)
	}
	if wrong.Status != purchasing.StatusReceived || wrong.Reversal != nil {
		t.Fatalf("new purchase = %+v", wrong.Purchase)
	}
	s.requireStock(0, nil, 20, 5_050*peso)

	plan, err := purchasing.PlanPurchaseReversal(s.as(auth.RoleOwner), s.db, wrong.ID)
	if err != nil || len(plan.Blockers) != 0 || len(plan.Balances) != 1 ||
		plan.Balances[0].QtyAfterMilli != 10_000 || *plan.Balances[0].AvgCostAfterMicros != 100*peso {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	s.requireStock(0, nil, 20, 5_050*peso)

	got, err := s.reverse(wrong.ID)
	if err != nil {
		t.Fatalf("reverse: %v", err)
	}
	s.requireStock(0, nil, 10, 100*peso)
	s.requireCostChain()
	if got.Status != purchasing.StatusReversed || got.Reversal == nil || got.Reversal.Reason != "wrong cost" ||
		got.Reversal.CreatedBy != s.userID || got.Reversal.CreatedByName != "Test Owner" {
		t.Fatalf("reversed purchase = %+v", got.Purchase)
	}

	page, err := purchasing.ListPurchases(s.as(auth.RoleOwner), s.db, s.tenantID, purchasing.ListPurchasesFilter{})
	if err != nil || page.Total != 2 {
		t.Fatalf("purchases = %+v, %v", page, err)
	}
	for _, p := range page.Items {
		if (p.ID == wrong.ID) != (p.Status == purchasing.StatusReversed) || (p.ID == wrong.ID) != (p.Reversal != nil) {
			t.Errorf("listed purchase = %+v", p)
		}
	}

	typ := inventory.MovementPurchaseReversal
	kardex, err := inventory.ListProductMovements(s.as(auth.RoleOwner), s.db, s.tenantID, s.products[0],
		inventory.KardexFilter{MovementType: &typ, IncludeCosts: true})
	if err != nil || len(kardex.Items) != 1 {
		t.Fatalf("kardex = %+v, %v; want the reversal", kardex, err)
	}
	m := kardex.Items[0]
	if m.QuantityDelta != "-10.000" || m.Cost.UnitCost != "10000.000000" || *m.Cost.AvgCostBefore != "5050.000000" ||
		*m.Cost.AvgCostAfter != "100.000000" || *m.Reason != "wrong cost" || m.Source.Type != inventory.SourcePurchaseReversal ||
		*m.Source.ID != got.Reversal.ID || *m.Source.Number != "FV-1" || *m.Source.PartyName != "Andina" {
		t.Fatalf("kardex row = %+v, source %+v, cost %+v", m, m.Source, m.Cost)
	}

	if _, err := s.reverse(wrong.ID); !errors.Is(err, purchasing.ErrAlreadyReversed) {
		t.Fatalf("second reversal: error = %v, want ErrAlreadyReversed", err)
	}
	if _, err := purchasing.PlanPurchaseReversal(s.as(auth.RoleOwner), s.db, wrong.ID); !errors.Is(err, purchasing.ErrAlreadyReversed) {
		t.Fatalf("plan of a reversed purchase: error = %v, want ErrAlreadyReversed", err)
	}
}

func TestReversePurchaseChecksRoleReasonAndTenant(t *testing.T) {
	tx := rolledBack(t)
	s := newShop(t, tx, 1)
	purchase := s.mustReceive(line{0, 1, 100})

	for _, role := range []string{auth.RoleCashier, auth.RoleWarehouse} {
		if _, err := purchasing.ReversePurchase(s.as(role), tx, purchase, "x"); !errors.Is(err, inventory.ErrForbidden) {
			t.Errorf("%s reverses: error = %v, want ErrForbidden", role, err)
		}
		if _, err := purchasing.PlanPurchaseReversal(s.as(role), tx, purchase); !errors.Is(err, inventory.ErrForbidden) {
			t.Errorf("%s plans: error = %v, want ErrForbidden", role, err)
		}
	}
	for _, reason := range []string{"  ", "a\tb"} {
		var invalid *purchasing.ValidationError
		if _, err := purchasing.ReversePurchase(s.as(auth.RoleOwner), tx, purchase, reason); !errors.As(err, &invalid) || invalid.Field != "reason" {
			t.Errorf("reason %q: error = %v, want a ValidationError on it", reason, err)
		}
	}
	other := newShop(t, tx, 1)
	for _, id := range []uuid.UUID{purchase, uuid.New()} {
		if _, err := other.reverse(id); !errors.Is(err, purchasing.ErrNotFound) {
			t.Errorf("reverse: error = %v, want ErrNotFound", err)
		}
		if _, err := purchasing.PlanPurchaseReversal(other.as(auth.RoleOwner), tx, id); !errors.Is(err, purchasing.ErrNotFound) {
			t.Errorf("plan: error = %v, want ErrNotFound", err)
		}
	}
	s.requireStock(0, nil, 1, 100*peso)
}

func TestReversePurchaseBlockers(t *testing.T) {
	pool := appPool(t)
	tests := map[string]struct {
		// run returns the purchase to reverse.
		run  func(s *shop) uuid.UUID
		want []inventory.ReversalBlockerCode
	}{
		"part was sold": {func(s *shop) uuid.UUID {
			id := s.mustReceive(line{0, 10, 100})
			s.sell(0, 4)
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerInsufficientQuantity}},
		"sold at a mistyped average": {func(s *shop) uuid.UUID {
			s.mustReceive(line{0, 10, 100})
			id := s.mustReceive(line{0, 10, 10_000})
			s.sell(0, 5)
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerNegativeValue}},
		"would leave only value": {func(s *shop) uuid.UUID {
			s.mustReceive(line{0, 10, 10_000})
			id := s.mustReceive(line{0, 10, 100})
			s.sell(0, 10)
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerValueWithoutStock}},
		"sold out since": {func(s *shop) uuid.UUID {
			id := s.mustReceive(line{0, 10, 100})
			s.sell(0, 10)
			s.mustReceive(line{0, 20, 200})
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerStockDepletedSince}},
		"received onto negative stock": {func(s *shop) uuid.UUID {
			s.sell(0, 5)
			id := s.mustReceive(line{0, 10, 100})
			s.mustReceive(line{0, 10, 1_000})
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerStockDepletedSince}},
		"cost corrected since": {func(s *shop) uuid.UUID {
			s.mustReceive(line{0, 10, 100})
			id := s.mustReceive(line{0, 10, 10_000})
			if _, err := inventory.AdjustCost(s.as(auth.RoleOwner), s.db, inventory.CostAdjustmentInput{
				ProductID: s.products[0], ExpectedAvgCostMicros: 5_050 * peso, NewUnitCostMicros: 20_000 * peso, Reason: "x",
			}); err != nil {
				s.t.Fatal(err)
			}
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerCostCorrectedSince}},
		"average would be out of range": {func(s *shop) uuid.UUID {
			id := s.mustReceive(line{0, 100, 0})
			s.mustReceive(line{0, 80, 90_000_000_000})
			s.sell(0, 79)
			return id
		}, []inventory.ReversalBlockerCode{inventory.BlockerCostOutOfRange}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tx, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
			s := newShop(t, tx, 1)
			s.requireBlocked(tt.run(s), tt.want...)
		})
	}
}

func TestReversePurchaseReportsEveryBlockedBalance(t *testing.T) {
	s := newShop(t, rolledBack(t), 3)
	id := s.mustReceive(line{0, 10, 100}, line{1, 10, 100}, line{2, 10, 100})
	s.sell(0, 1)
	s.sell(2, 1)
	blockers := s.requireBlocked(id, inventory.BlockerInsufficientQuantity, inventory.BlockerInsufficientQuantity)
	got := []uuid.UUID{blockers[0].ProductID, blockers[1].ProductID}
	if !slices.Contains(got, s.products[0]) || !slices.Contains(got, s.products[2]) {
		t.Fatalf("blocked products = %v, want the first and third", got)
	}
	// Not even the product without a blocker changed.
	s.requireStock(1, nil, 10, 100*peso)
}

func TestReversePurchaseToleratesRounding(t *testing.T) {
	s := newShop(t, rolledBack(t), 2)

	// 2 free units and 1 at 1 peso average 0.333333, so taking the peso back leaves
	// -0.000001 pesos.
	s.mustReceive(line{0, 2, 0})
	id := s.mustReceive(line{0, 1, 1})
	s.requireStock(0, nil, 3, 333_333)
	s.mustReverse(id)
	s.requireStock(0, nil, 2, 0)

	// The only stock ever, with an opening cost to go back to.
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		return inventory.ApplyInitialStock(ctx, tx, inventory.Source{Type: inventory.SourceCatalogImport}, []inventory.InitialStockItem{
			{LocationID: s.locationID, ProductID: s.products[1], UnitCostMicros: 50 * peso},
		})
	})
	id = s.mustReceive(line{1, 1, 1}, line{1, 2, 0})
	s.requireStock(1, nil, 3, 333_333)
	s.mustReverse(id)
	s.requireStock(1, nil, 0, 50*peso)
	s.requireCostChain()
}

// receiveMicros posts a one-line purchase with a cost finer than one cent, which
// a purchase only gets from a presentation of several units.
func (s *shop) receiveMicros(product int, units, micros int64) uuid.UUID {
	s.t.Helper()
	purchaseID := uuid.New()
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
			TenantID: s.tenantID, ID: purchaseID, SupplierID: s.supplierID, LocationID: s.locationID,
			PurchasedOn: pgtype.Date{Time: time.Now(), Valid: true}, FiscalProfileID: s.fiscalProfileID, SubtotalCents: 1, TotalCents: 1, CreatedBy: s.userID,
		}); err != nil {
			return err
		}
		movements, err := inventory.ApplyMovements(ctx, tx, inventory.Source{Type: inventory.SourcePurchase, ID: &purchaseID}, []inventory.Movement{{
			LocationID: s.locationID, ProductID: s.products[product],
			Type: inventory.MovementPurchaseIn, QtyMilli: units * inventory.QtyScale, UnitCostMicros: &micros,
		}})
		if err != nil {
			return err
		}
		_, err = q.CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
			TenantID: s.tenantID, PurchaseID: purchaseID, LineNumber: 1, ProductID: s.products[product],
			PresentationID: s.presentations[product], MovementID: movements[0].ID, Quantity: number(units),
			ConversionFactor: number(1), BaseQuantity: number(units), UnitCostCents: 1,
			BaseUnitCost: pgtype.Numeric{Int: big.NewInt(micros), Exp: -6, Valid: true}, TaxType: "excluido", TaxRate: number(0), TaxBaseCents: units, LineTotalCents: units,
		})
		return err
	})
	return purchaseID
}

func TestReversePurchaseRestoresTheExactCost(t *testing.T) {
	const third = 33_333_333 // 33.333333 pesos
	s := newShop(t, rolledBack(t), 4)

	// Both purchases, newest first.
	a := s.mustReceive(line{0, 10, 100})
	b := s.receiveMicros(0, 300, third)
	s.mustReverse(b)
	s.requireStock(0, nil, 10, 100*peso)
	s.mustReverse(a)
	s.requireStock(0, nil, 0, 0)

	// The rounded average of 3,000,001 units is off by more than a peso in total.
	s.mustReceive(line{1, 1, 1})
	b = s.receiveMicros(1, 3_000_000, third)
	s.mustReverse(b)
	s.requireStock(1, nil, 1, peso)

	// A reversed purchase in between counts as no movement, whichever its position.
	s.mustReceive(line{2, 10, 70})
	a = s.receiveMicros(2, 300, third)
	b = s.receiveMicros(2, 700, third)
	s.mustReverse(b)
	s.mustReverse(a)
	s.requireStock(2, nil, 10, 70*peso)
	a = s.receiveMicros(2, 300, third)
	b = s.receiveMicros(2, 700, third)
	s.mustReverse(a)
	s.mustReverse(b)
	s.requireStock(2, nil, 10, 70*peso)

	// Two lines of one product.
	s.mustReceive(line{3, 1, 7})
	s.mustReverse(s.mustReceive(line{3, 999_999, 3}, line{3, 1_000_000, 11}))
	s.requireStock(3, nil, 1, 7*peso)
	s.requireCostChain()
}

func TestReversePurchaseDoesNotRestoreTheCostOfAReversedOne(t *testing.T) {
	s := newShop(t, rolledBack(t), 2)
	a := s.mustReceive(line{0, 10, 10_000})
	b := s.mustReceive(line{0, 10, 100})
	s.mustReverse(a)
	s.requireStock(0, nil, 10, 100*peso)
	s.mustReverse(b)
	s.requireStock(0, nil, 0, 0)

	// The same with a cost from before both.
	s.mustReceive(line{1, 10, 70})
	s.sell(1, 10)
	a = s.mustReceive(line{1, 10, 10_000})
	b = s.mustReceive(line{1, 10, 100})
	c := s.mustReceive(line{1, 10, 200})
	s.mustReverse(b)
	s.mustReverse(a)
	s.mustReverse(c)
	s.requireStock(1, nil, 0, 70*peso)
	s.requireCostChain()
}

// TestReversePurchaseKeepsTheValueOfAnEarlierReversal reverses a purchase from
// before a sale, then the last one. Going back to the cost before the last one
// (75) would put back value that the first reversal took out.
func TestReversePurchaseKeepsTheValueOfAnEarlierReversal(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	s.mustReceive(line{0, 10, 50})
	early := s.mustReceive(line{0, 10, 100})
	s.sell(0, 5)
	s.requireStock(0, nil, 15, 75*peso)
	last := s.mustReceive(line{0, 10, 200})
	s.mustReverse(early)
	s.mustReverse(last)
	// 1500 bought - 375 sold - 1000 reversed = 125 for 5 units, plus rounding.
	s.requireStock(0, nil, 5, 25*peso+1)
	s.requireCostChain()
}

// TestReversePurchaseToleratesAmplifiedRounding reverses a large purchase after
// another one, so its rounding, 0.07 pesos in total, lands on 12 units. The next
// reversal leaves less than nothing by that much, which is not a real loss.
func TestReversePurchaseToleratesAmplifiedRounding(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	s.mustReceive(line{0, 1, 0})
	paid := s.mustReceive(line{0, 10, 100})
	large := s.receiveMicros(0, 105_982, 33_333_333)
	s.mustReceive(line{0, 1, 0})
	s.mustReverse(large)
	s.requireStock(0, nil, 12, 83_327_170) // 83.333333 without rounding.
	s.mustReverse(paid)
	s.requireStock(0, nil, 2, 0)
	s.requireCostChain()
}

func TestInventoryReversePurchaseChecksTheReversal(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	a := s.mustReceive(line{0, 10, 100})
	b := s.mustReceive(line{0, 10, 100})
	done := s.mustReceive(line{0, 10, 100})
	s.mustReceive(line{0, 10, 100})
	reversed, err := s.reverse(done)
	if err != nil {
		t.Fatal(err)
	}
	s.requireStock(0, nil, 30, 100*peso)

	var ofB uuid.UUID
	apply := func(purchaseID, reversalID uuid.UUID) error {
		return s.do(s.db, func(ctx context.Context, tx pgx.Tx) error {
			return inventory.ReversePurchase(ctx, tx, purchaseID, reversalID, "x")
		})
	}
	s.must(func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).CreatePurchaseReversal(ctx, store.CreatePurchaseReversalParams{
			TenantID: s.tenantID, PurchaseID: b, Reason: "x", CreatedBy: s.userID,
		})
		ofB = row.ID
		return err
	})
	for name, ids := range map[string][2]uuid.UUID{
		"unknown reversal":             {a, uuid.New()},
		"reversal of another purchase": {a, ofB},
		"unknown purchase":             {uuid.New(), ofB},
		"applied before":               {done, reversed.Reversal.ID},
	} {
		if err := apply(ids[0], ids[1]); !errors.Is(err, inventory.ErrInvalidMovement) {
			t.Errorf("%s: error = %v, want ErrInvalidMovement", name, err)
		}
	}
	s.requireStock(0, nil, 30, 100*peso)

	if err := apply(b, ofB); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if err := apply(b, ofB); !errors.Is(err, inventory.ErrInvalidMovement) {
		t.Fatalf("second call: error = %v, want ErrInvalidMovement", err)
	}
	s.requireStock(0, nil, 20, 100*peso)
}

func TestReversePurchaseLeavesTheHighestAverageInRange(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	id := s.mustReceive(line{0, 100, 0})
	s.mustReceive(line{0, 80, 9_000_000_000})
	s.sell(0, 79)
	s.mustReverse(id)
	s.requireStock(0, nil, 1, 404_000_000_000*peso)
}

func TestReversePurchaseWithTwoLinesOfOneProduct(t *testing.T) {
	s := newShop(t, rolledBack(t), 2)
	s.mustReceive(line{0, 5, 50}, line{1, 5, 50})
	id := s.mustReceive(line{0, 10, 100}, line{1, 5, 400}, line{0, 5, 400}, line{1, 10, 100})
	s.requireStock(0, nil, 20, 162_500_000)
	s.requireStock(1, nil, 20, 162_500_000)
	before := s.count("inventory_movements")
	s.mustReverse(id)
	s.requireStock(0, nil, 5, 50*peso)
	s.requireStock(1, nil, 5, 50*peso)
	s.requireCostChain()
	if got := s.count("inventory_movements") - before; got != 4 {
		t.Fatalf("reversal wrote %d movements, want one per line", got)
	}
}

func TestReversePurchaseOfLots(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	if _, err := inventory.ConfigureLotTracking(s.as(auth.RoleOwner), s.db, s.products[0], inventory.LotTrackingInput{RequiresLot: true}); err != nil {
		t.Fatal(err)
	}
	_, a := s.receiveLot(0, "A", 30, 10, 100)
	wrong, _ := s.receiveLot(0, "A", 30, 10, 10_000)
	_, b := s.receiveLot(0, "B", 60, 10, 700)
	s.mustReverse(wrong)
	s.requireStock(0, &a, 10, 100*peso)
	s.requireStock(0, &b, 10, 700*peso)
	s.requireCostChain()
}

func TestReversePurchaseOfExpiredLot(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	if _, err := inventory.ConfigureLotTracking(s.as(auth.RoleOwner), s.db, s.products[0], inventory.LotTrackingInput{RequiresLot: true}); err != nil {
		t.Fatal(err)
	}
	id, lot := s.receiveLot(0, "OLD", -1, 10, 100)
	blockers := s.requireBlocked(id, inventory.BlockerBatchExpired)
	if *blockers[0].BatchID != lot {
		t.Fatalf("blocked lot = %s, want %s", blockers[0].BatchID, lot)
	}
}

func TestReversePurchaseIntoEmptyStockRestoresItsLastCost(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	s.mustReceive(line{0, 10, 70})
	s.sell(0, 10)
	id := s.mustReceive(line{0, 10, 100})
	s.mustReverse(id)
	s.requireStock(0, nil, 0, 70*peso)
}

func TestReversedInvoiceCanBeEnteredAgain(t *testing.T) {
	s := newShop(t, rolledBack(t), 1)
	for i := range 3 {
		purchase, err := s.receive([]string{"FV-9", "fv-9", "Fv-9"}[i], line{0, 1, 100})
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		if _, err := s.receive("FV-9", line{0, 1, 100}); !errors.Is(err, purchasing.ErrDuplicateInvoice) {
			t.Fatalf("duplicate of attempt %d: error = %v, want ErrDuplicateInvoice", i+1, err)
		}
		s.mustReverse(purchase.ID)
	}
}

// race runs fn n times at once and returns how many succeeded. Every failure
// must be want.
func race(t *testing.T, n int, want error, fn func() error) (succeeded int) {
	t.Helper()
	start := make(chan struct{})
	errs := make(chan error, n)
	for range n {
		go func() {
			<-start
			errs <- fn()
		}()
	}
	close(start)
	for range n {
		switch err := <-errs; {
		case err == nil:
			succeeded++
		case !errors.Is(err, want):
			t.Errorf("error = %v, want %v", err, want)
		}
	}
	return succeeded
}

func TestConcurrentReversalsOfOnePurchase(t *testing.T) {
	s := newShop(t, appPool(t), 1)
	s.mustReceive(line{0, 10, 100})
	for range 5 {
		id := s.mustReceive(line{0, 10, 10_000})
		if n := race(t, 2, purchasing.ErrAlreadyReversed, func() error { _, err := s.reverse(id); return err }); n != 1 {
			t.Fatalf("%d reversals succeeded, want 1", n)
		}
		s.requireStock(0, nil, 10, 100*peso)
	}
	s.requireCostChain()
}

func TestConcurrentReentriesOfAReversedInvoice(t *testing.T) {
	s := newShop(t, appPool(t), 1)
	purchase, err := s.receive("FV-7", line{0, 1, 100})
	if err != nil {
		t.Fatal(err)
	}
	s.mustReverse(purchase.ID)
	if n := race(t, 5, purchasing.ErrDuplicateInvoice, func() error { _, err := s.receive("fv-7", line{0, 1, 100}); return err }); n != 1 {
		t.Fatalf("%d re-entries succeeded, want 1", n)
	}
	s.requireStock(0, nil, 1, 100*peso)
}

// TestReversalSeesTheSaleItWaitedFor starts a reversal while a sale of the same
// stock is not committed yet.
func TestReversalSeesTheSaleItWaitedFor(t *testing.T) {
	pool := appPool(t)
	s := newShop(t, pool, 1)
	id := s.mustReceive(line{0, 10, 100})

	sale, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sale.Rollback(context.WithoutCancel(t.Context())) }()
	if err := s.sellIn(sale, 0, 1); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.reverse(id); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("the reversal did not wait for the sale: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := sale.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, inventory.ErrReversalBlocked) {
		t.Fatalf("reverse: error = %v, want ErrReversalBlocked", err)
	}
	s.requireStock(0, nil, 9, 100*peso)
}

// TestConcurrentStockChangesKeepTheCostChain mixes sales, purchases, and
// reversals of the same products, each listing them in its own order.
func TestConcurrentStockChangesKeepTheCostChain(t *testing.T) {
	const workers, rounds = 8, 8
	s := newShop(t, appPool(t), 2)
	s.mustReceive(line{0, 1_000, 100}, line{1, 1_000, 100})

	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds*2)
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			first := w / 2 % 2
			for round := range rounds {
				if w%2 == 0 {
					errs <- s.sellLines(s.db,
						inventory.SaleLine{LocationID: s.locationID, ProductID: s.products[first], QtyMilli: 1_500},
						inventory.SaleLine{LocationID: s.locationID, ProductID: s.products[1-first], QtyMilli: 2_500},
					)
					continue
				}
				purchase, err := s.receive("", line{first, 3, int64(100 + 37*w + round)}, line{1 - first, 7, int64(300 - 11*round)})
				errs <- err
				if err == nil && round%2 == 0 {
					_, err := s.reverse(purchase.ID)
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	s.requireCostChain()
}
