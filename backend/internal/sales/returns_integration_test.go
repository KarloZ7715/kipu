package sales_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func (f *salesFixture) mustSell(t *testing.T, in sales.CreateSaleInput) sales.SaleDetail {
	t.Helper()
	in.ClientSaleID, in.SessionID = uuid.New(), f.sessionID
	sale, _, err := sales.CreateSale(f.ctx, f.pool, in)
	if err != nil {
		t.Fatalf("CreateSale() error = %v", err)
	}
	return sale
}

func paidWith(method pos.PaymentMethod, cents int64) []sales.PaymentInput {
	p := sales.PaymentInput{Method: method, AmountCents: cents}
	if method == pos.PaymentCash {
		p.TenderedCents = &cents
	}
	return []sales.PaymentInput{p}
}

func back(allocation uuid.UUID, quantity string, destination sales.ReturnDestination) sales.ReturnItemInput {
	return sales.ReturnItemInput{AllocationID: allocation, Quantity: quantity, Destination: destination}
}

func (f *salesFixture) due(t *testing.T, sale sales.SaleDetail, items ...sales.ReturnItemInput) sales.ReturnPreview {
	t.Helper()
	preview, err := sales.PreviewReturn(f.ctx, f.pool, f.tenantID, sale.ID, nil, items)
	if err != nil {
		t.Fatalf("PreviewReturn() error = %v", err)
	}
	return preview
}

func (f *salesFixture) returnInput(sale sales.SaleDetail, refunds []sales.RefundInput, items ...sales.ReturnItemInput) sales.CreateReturnInput {
	return sales.CreateReturnInput{
		ID: uuid.New(), SaleID: sale.ID, SessionID: f.sessionID, Kind: sales.ReturnPartial, Reason: "Did not like it",
		Items: items, Refunds: refunds,
	}
}

func refund(method pos.PaymentMethod, cents int64) []sales.RefundInput {
	if cents == 0 {
		return nil
	}
	return []sales.RefundInput{{Method: method, AmountCents: cents}}
}

// inTenant reads with the tenant of f.
func (f *salesFixture) inTenant(t *testing.T, read func(tx pgx.Tx, q *store.Queries) error) {
	t.Helper()
	if err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error { return read(tx, store.New(tx)) }); err != nil {
		t.Fatal(err)
	}
}

func TestPartialReturnsAddUpToWhatWasPaid(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeResponsableIVA), false)
	_, soap := f.createProductAndPresentation(t, "Soap", 333_333, true, "iva_19", num(1900, -2), num(1000, -3), false)
	_, cheese := f.createProductAndPresentation(t, "Cheese", 1_111_100, false, "iva_5", num(500, -2), num(1000, -3), false)

	// 3 soaps less 10,001 is 989,998 and 0.7 cheeses are 777,770. 7,777 off both
	// leaves prices, taxes, and a cash rounding that never divide evenly.
	sell := func(method pos.PaymentMethod) (sales.SaleDetail, int64) {
		in := sales.CreateSaleInput{
			DiscountCents: 7_777,
			Items: []sales.SaleItemInput{
				{PresentationID: soap, Quantity: "3", DiscountCents: 10_001},
				{PresentationID: cheese, Quantity: "0.7"},
			},
		}
		total := int64(1_798_708)
		paid := total
		if method == pos.PaymentCash {
			paid += pos.RoundCash50Delta(total)
		}
		in.Payments = paidWith(method, paid)
		sale := f.mustSell(t, in)
		if sale.TotalCents != total {
			t.Fatalf("total = %d, want %d", sale.TotalCents, total)
		}
		return sale, paid
	}

	for _, method := range []pos.PaymentMethod{pos.PaymentCash, pos.PaymentNequi} {
		t.Run(string(method), func(t *testing.T) {
			sale, paid := sell(method)
			soapLot, cheeseLot := sale.Items[0].Allocations[0].ID, sale.Items[1].Allocations[0].ID
			var refunded, total int64
			steps := [][]sales.ReturnItemInput{
				{back(soapLot, "1", sales.DestinationRestock)},
				{back(cheeseLot, "0.001", sales.DestinationWriteoff)},
				{back(cheeseLot, "0.35", sales.DestinationRestock), back(soapLot, "1", sales.DestinationWriteoff)},
				{back(cheeseLot, "0.349", sales.DestinationRestock), back(soapLot, "0.5", sales.DestinationWriteoff), back(soapLot, "0.5", sales.DestinationRestock)},
			}
			for i, items := range steps {
				due := f.due(t, sale, items...)
				cents := due.Due.MoneyCents
				if method == pos.PaymentCash {
					cents = due.Due.CashCents
					if cents%pos.CashRoundingStepCents != 0 {
						t.Errorf("step %d gives back %d in cash", i, cents)
					}
				}
				got, created, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(method, cents), items...))
				if err != nil || !created {
					t.Fatalf("step %d: CreateReturn() = %t, %v", i, created, err)
				}
				if got.TotalCents != due.TotalCents || got.RoundingCents != cents-got.TotalCents || int(got.Sequence) != i+1 {
					t.Errorf("step %d = %+v, want a total of %d", i, got, due.TotalCents)
				}
				refunded, total = refunded+cents, total+got.TotalCents
			}
			if refunded != paid || total != sale.TotalCents {
				t.Errorf("gave back %d of %d paid, for %d of %d sold", refunded, paid, total, sale.TotalCents)
			}

			left, err := sales.ListReturns(f.ctx, f.pool, f.tenantID, sale.ID, nil)
			if err != nil || len(left.Returns) != 4 || left.Stock[0].Remaining != "0.000" || left.Stock[1].Returned != "0.700" {
				t.Errorf("ListReturns() = %+v, %v; want nothing left", left, err)
			}
			_, _, err = sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, nil, back(soapLot, "0.001", sales.DestinationRestock)))
			var tooLarge *sales.ReturnTooLargeError
			if !errors.As(err, &tooLarge) || tooLarge.Remaining != "0.000" {
				t.Errorf("CreateReturn() of nothing left error = %v, want ReturnTooLargeError", err)
			}
		})
	}
}

// Two units of $ 8.950 less 10% are $ 16.110, and their share of $ 2.000 off
// the sale is $ 893,26.
func TestReturnProratesBothDiscounts(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeResponsableIVA), false)
	_, shampoo := f.createProductAndPresentation(t, "Shampoo", 895_000, true, "iva_19", num(1900, -2), num(1000, -3), false)
	_, diapers := f.createProductAndPresentation(t, "Diapers", 1_996_000, true, "iva_5", num(500, -2), num(1000, -3), false)
	ten := "10"
	sale := f.mustSell(t, sales.CreateSaleInput{
		DiscountCents: 200_000,
		Items: []sales.SaleItemInput{
			{PresentationID: shampoo, Quantity: "2", DiscountPercent: &ten},
			{PresentationID: diapers, Quantity: "1"},
		},
		Payments: paidWith(pos.PaymentCash, 3_405_000),
	})
	lot := sale.Items[0].Allocations[0].ID

	one := back(lot, "1", sales.DestinationRestock)
	if got := f.due(t, sale, one); got.TotalCents != 760_837 || got.Due.CashCents != 760_000 {
		t.Fatalf("PreviewReturn() = %+v, want $ 7.608,37 and $ 7.600 in cash", got)
	}
	got, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentCash, 760_000), one))
	if err != nil || got.TotalCents != 760_837 || got.TaxTotalCents != 121_478 {
		t.Errorf("CreateReturn() = %+v, %v; want $ 7.608,37 with $ 1.214,78 of IVA", got, err)
	}
	var tooLarge *sales.ReturnTooLargeError
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentCash, 1_520_000), back(lot, "2", sales.DestinationRestock))); !errors.As(err, &tooLarge) || tooLarge.Remaining != "1.000" {
		t.Errorf("two more units error = %v, want ReturnTooLargeError with one left", err)
	}
}

func TestReturnKeepsTheCostOfTheSale(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	product, rice := f.createProductAndPresentation(t, "Rice", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, product, nil, 4_000, 1_000_000_000)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items:    []sales.SaleItemInput{{PresentationID: rice, Quantity: "3"}},
		Payments: paidWith(pos.PaymentNequi, 1_500_000),
	})
	// One left at 1,000 and one more at 3,000: two at 2,000.
	f.addStock(t, product, nil, 1_000, 3_000_000_000)

	lot := sale.Items[0].Allocations[0].ID
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentNequi, 1_500_000),
		back(lot, "2", sales.DestinationRestock), back(lot, "1", sales.DestinationWriteoff))); err != nil {
		t.Fatalf("CreateReturn() error = %v", err)
	}
	page, err := inventory.ListProductMovements(f.ctx, f.pool, f.tenantID, product, inventory.KardexFilter{IncludeCosts: true})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ kind, delta, balance, cost, average string }
	var got []row
	for _, m := range page.Items[:3] {
		if m.Source.Type != inventory.SourceSaleReturn || *m.Reason != "Did not like it" {
			t.Errorf("movement = %+v, want one of the return", m)
		}
		got = append(got, row{string(m.Type), m.QuantityDelta, m.BalanceAfter, m.Cost.UnitCost, *m.Cost.AvgCostAfter})
	}
	// The two for sale average in at 1,000, and the written off one leaves the
	// balance as it was.
	want := []row{
		{"writeoff", "-1.000", "4.000", "1000.000000", "1500.000000"},
		{"return_in", "1.000", "5.000", "1000.000000", "1500.000000"},
		{"return_in", "2.000", "4.000", "1000.000000", "1500.000000"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("kardex = %+v\nwant %+v", got, want)
	}
}

func TestReturnGoesBackToItsLots(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), true)
	product, pills := f.createProductAndPresentation(t, "Pills", 100_000, true, "excluido", num(0, -2), num(1000, -3), true)
	soon := f.createBatch(t, product, "SOON", time.Now().AddDate(0, 1, 0))
	later := f.createBatch(t, product, "LATER", time.Now().AddDate(1, 0, 0))
	f.addStock(t, product, &soon, 2_000, 1_000_000)
	f.addStock(t, product, &later, 5_000, 2_000_000)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items:    []sales.SaleItemInput{{PresentationID: pills, Quantity: "4"}},
		Payments: paidWith(pos.PaymentNequi, 400_000),
	})
	returns, err := sales.ListReturns(f.ctx, f.pool, f.tenantID, sale.ID, nil)
	if err != nil || len(returns.Stock) != 2 || *returns.Stock[0].LotCode != "SOON" || returns.Stock[1].Sold != "2.000" {
		t.Fatalf("ListReturns() = %+v, %v; want two units of each lot", returns, err)
	}
	first, second := returns.Stock[0].AllocationID, returns.Stock[1].AllocationID

	var tooLarge *sales.ReturnTooLargeError
	if _, err := sales.PreviewReturn(f.ctx, f.pool, f.tenantID, sale.ID, nil, []sales.ReturnItemInput{back(first, "3", sales.DestinationRestock)}); !errors.As(err, &tooLarge) || tooLarge.Remaining != "2.000" {
		t.Errorf("PreviewReturn() of 3 to a lot that gave 2 error = %v, want ReturnTooLargeError", err)
	}
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentNequi, 300_000),
		back(second, "2", sales.DestinationRestock), back(first, "1", sales.DestinationRestock))); err != nil {
		t.Fatalf("CreateReturn() error = %v", err)
	}
	stock := func() map[uuid.UUID]string {
		batches, err := inventory.ListProductBatches(f.ctx, f.pool, f.tenantID, product, false)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]string{}
		for _, b := range batches.Balances {
			out[*b.BatchID] = b.Quantity
		}
		return out
	}
	if got := stock(); got[soon] != "1.000" || got[later] != "5.000" {
		t.Errorf("stock = %v, want 1 and 5", got)
	}
}

// Lots never change, so this one was already expired when the stock comes back.
func TestExpiredStockIsOnlyWrittenOff(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), true)
	product, _ := f.createProductAndPresentation(t, "Pills", 100_000, true, "excluido", num(0, -2), num(1000, -3), true)
	expired := f.createBatch(t, product, "OLD", time.Now().AddDate(0, 0, -5))
	f.addStock(t, product, &expired, 2_000, 1_000_000)

	for _, writeoff := range []bool{false, true} {
		errRollback := errors.New("rollback")
		err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
			moved, err := inventory.ReturnStock(f.ctx, tx, uuid.New(), "Expired", f.ownerID, []inventory.ReturnedStock{{
				LocationID: f.locationID, ProductID: product, BatchID: &expired, QtyMilli: 1_000, UnitCostMicros: 3_000_000, Writeoff: writeoff,
			}})
			if err != nil {
				return err
			}
			out, err := store.New(tx).GetMovement(f.ctx, store.GetMovementParams{TenantID: f.tenantID, ID: *moved[0].WriteoffID})
			if err != nil {
				return err
			}
			if *out.ReasonCode != "expired" || out.AuthorizedBy == nil {
				t.Errorf("write-off = %+v, want it expired and authorized", out)
			}
			return errRollback
		})
		if want := map[bool]error{false: inventory.ErrBatchExpired, true: errRollback}[writeoff]; !errors.Is(err, want) {
			t.Errorf("ReturnStock() with writeoff %t error = %v, want %v", writeoff, err, want)
		}
	}
}

func TestReturnIsRecordedOnce(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := f.createProductAndPresentation(t, "Rice", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: rice, Quantity: "3"}}, Payments: paidWith(pos.PaymentCash, 1_500_000),
	})
	lot := sale.Items[0].Allocations[0].ID

	// The same request at once, and two different ones for the same units.
	same := f.returnInput(sale, refund(pos.PaymentCash, 500_000), back(lot, "1", sales.DestinationRestock))
	run := func(inputs ...sales.CreateReturnInput) (created int, errs []error) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, in := range inputs {
			wg.Go(func() {
				_, isNew, err := sales.CreateReturn(f.ctx, f.pool, in)
				mu.Lock()
				defer mu.Unlock()
				if isNew {
					created++
				}
				if err != nil {
					errs = append(errs, err)
				}
			})
		}
		wg.Wait()
		return created, errs
	}
	if created, errs := run(same, same, same); created != 1 || errs != nil {
		t.Fatalf("the same return at once was created %d times, %v", created, errs)
	}
	both := back(lot, "2", sales.DestinationRestock)
	created, errs := run(f.returnInput(sale, refund(pos.PaymentCash, 1_000_000), both), f.returnInput(sale, refund(pos.PaymentCash, 1_000_000), both))
	var tooLarge *sales.ReturnTooLargeError
	if created != 1 || len(errs) != 1 || !errors.As(errs[0], &tooLarge) {
		t.Fatalf("two returns of the same units: %d created, %v; want one and ReturnTooLargeError", created, errs)
	}

	// The database rejects a refund added to a recorded return.
	err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		return store.New(tx).CreateSaleReturnRefund(f.ctx, store.CreateSaleReturnRefundParams{
			TenantID: f.tenantID, ReturnID: same.ID, Method: "nequi", AmountCents: 1,
		})
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "sale_returns_refunds_match" {
		t.Errorf("late refund error = %v, want sale_returns_refunds_match", err)
	}

	changed := same
	changed.Reason = "Another reason"
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, changed); !errors.Is(err, sales.ErrReturnConflict) {
		t.Errorf("CreateReturn() with a used ID error = %v, want ErrReturnConflict", err)
	}
	f.closeSession(t)
	if again, isNew, err := sales.CreateReturn(f.ctx, f.pool, same); err != nil || isNew || again.ID != same.ID {
		t.Errorf("repeated CreateReturn() after closing = %+v, %t, %v; want the first one", again, isNew, err)
	}
	other := f.returnInput(sale, nil, back(lot, "1", sales.DestinationRestock))
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, other); !errors.Is(err, sales.ErrSessionClosed) {
		t.Errorf("CreateReturn() in a closed session error = %v, want ErrSessionClosed", err)
	}
}

// Readers wait for a return in progress, so they never see half of it.
func TestReadingWaitsForAReturnInProgress(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := f.createProductAndPresentation(t, "Rice", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: rice, Quantity: "3"}}, Payments: paidWith(pos.PaymentCash, 1_500_000),
	})
	one := back(sale.Items[0].Allocations[0].ID, "1", sales.DestinationRestock)
	first := f.returnInput(sale, refund(pos.PaymentCash, 500_000), one)
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, first); err != nil {
		t.Fatal(err)
	}

	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(f.ctx)) }()
	if _, _, err := sales.CreateReturn(f.ctx, tx, f.returnInput(sale, refund(pos.PaymentCash, 500_000), one)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	done := make(chan string, 3)
	wg.Go(func() {
		got, err := sales.ListReturns(f.ctx, f.pool, f.tenantID, sale.ID, nil)
		if err != nil || len(got.Returns) != 2 || got.Stock[0].Returned != "2.000" {
			t.Errorf("ListReturns() = %+v, %v; want both returns", got, err)
		}
		done <- "ListReturns()"
	})
	wg.Go(func() {
		if _, isNew, err := sales.CreateReturn(f.ctx, f.pool, first); err != nil || isNew {
			t.Errorf("repeated CreateReturn() = %t, %v", isNew, err)
		}
		done <- "a repeated CreateReturn()"
	})
	wg.Go(func() {
		if _, err := sales.PreviewReturn(f.ctx, f.pool, f.tenantID, sale.ID, nil, []sales.ReturnItemInput{one}); err != nil {
			t.Errorf("PreviewReturn() error = %v", err)
		}
		done <- "PreviewReturn()"
	})
	select {
	case name := <-done:
		t.Errorf("%s did not wait", name)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

func TestOneUnitGivesBackItsPrice(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeResponsableIVA), false)
	_, soap := f.createProductAndPresentation(t, "Soap", 100_000, true, "iva_19", num(1900, -2), num(1000, -3), false)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: soap, Quantity: "4"}}, Payments: paidWith(pos.PaymentNequi, 400_000),
	})
	// Its base and its tax both round up, but no one pays that cent.
	for i := range 4 {
		one := back(sale.Items[0].Allocations[0].ID, "1", sales.DestinationRestock)
		if got := f.due(t, sale, one); got.Due.MoneyCents != 100_000 {
			t.Errorf("unit %d gives back %d, want 100,000", i, got.Due.MoneyCents)
		}
		if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentNequi, 100_000), one)); err != nil {
			t.Fatalf("unit %d: %v", i, err)
		}
	}
}

func TestVoidReturnsTheWholeSale(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := f.createProductAndPresentation(t, "Rice", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	sell := func() (sales.SaleDetail, uuid.UUID) {
		sale := f.mustSell(t, sales.CreateSaleInput{
			Items: []sales.SaleItemInput{{PresentationID: rice, Quantity: "2"}}, Payments: paidWith(pos.PaymentCash, 1_000_000),
		})
		return sale, sale.Items[0].Allocations[0].ID
	}
	void := func(sale sales.SaleDetail, cents int64, items ...sales.ReturnItemInput) error {
		in := f.returnInput(sale, refund(pos.PaymentCash, cents), items...)
		in.Kind = sales.ReturnVoid
		_, _, err := sales.CreateReturn(f.ctx, f.pool, in)
		return err
	}
	isKindError := func(err error) bool {
		var ve *sales.ValidationError
		return errors.As(err, &ve) && ve.Field == "kind"
	}

	sale, lot := sell()
	if err := void(sale, 500_000, back(lot, "1", sales.DestinationRestock)); !isKindError(err) {
		t.Errorf("void of a part error = %v, want one at kind", err)
	}
	if err := void(sale, 1_000_000, back(lot, "2", sales.DestinationRestock)); err != nil {
		t.Errorf("void error = %v", err)
	}
	sale, lot = sell()
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentCash, 500_000), back(lot, "1", sales.DestinationRestock))); err != nil {
		t.Fatal(err)
	}
	if err := void(sale, 500_000, back(lot, "1", sales.DestinationRestock)); !isKindError(err) {
		t.Errorf("void after a return error = %v, want one at kind", err)
	}
}

func TestRefundsMatchWhatIsDue(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := f.createProductAndPresentation(t, "Rice", 1_000_000, true, "excluido", num(0, -2), num(1000, -3), false)
	var customer uuid.UUID
	f.inTenant(t, func(tx pgx.Tx, _ *store.Queries) error {
		return tx.QueryRow(f.ctx, `INSERT INTO customers (tenant_id, document_type, document_number, name, data_basis, data_purpose, created_by)
			VALUES ($1, 'cc', '1067890123', 'Buyer', 'legal_obligation', 'Invoicing', $2) RETURNING id`, f.tenantID, f.ownerID).Scan(&customer)
	})
	three := int64(300_000)
	sale := f.mustSell(t, sales.CreateSaleInput{
		CustomerID: &customer,
		Items:      []sales.SaleItemInput{{PresentationID: rice, Quantity: "1"}},
		Payments: []sales.PaymentInput{
			{Method: pos.PaymentOnAccount, AmountCents: 700_000},
			{Method: pos.PaymentCash, AmountCents: three, TenderedCents: &three},
		},
	})
	lot := sale.Items[0].Allocations[0].ID

	// The debt goes first: half of the sale is 500,000 of the 700,000 owed.
	half := back(lot, "0.5", sales.DestinationRestock)
	if due := f.due(t, sale, half).Due; due != (sales.RefundDue{OnAccountCents: 500_000}) {
		t.Errorf("due = %+v, want only debt", due)
	}
	var mismatch *sales.RefundMismatchError
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentCash, 500_000), half)); !errors.As(err, &mismatch) || mismatch.Due.OnAccountCents != 500_000 {
		t.Fatalf("cash for an unpaid sale error = %v, want RefundMismatchError", err)
	}
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentOnAccount, 500_000), half)); err != nil {
		t.Fatal(err)
	}
	if due := f.due(t, sale, half).Due; due != (sales.RefundDue{OnAccountCents: 200_000, MoneyCents: 300_000, CashCents: 300_000}) {
		t.Errorf("due of the rest = %+v, want 200,000 of debt and 300,000", due)
	}
	for name, refunds := range map[string][]sales.RefundInput{
		"nothing":        nil,
		"one cent more":  {{Method: pos.PaymentOnAccount, AmountCents: 200_000}, {Method: pos.PaymentNequi, AmountCents: 300_001}},
		"no debt":        {{Method: pos.PaymentNequi, AmountCents: 500_000}},
		"cash and nequi": {{Method: pos.PaymentOnAccount, AmountCents: 200_000}, {Method: pos.PaymentNequi, AmountCents: 100_001}, {Method: pos.PaymentCash, AmountCents: 199_999}},
	} {
		if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refunds, half)); !errors.As(err, &mismatch) {
			t.Errorf("%s: error = %v, want RefundMismatchError", name, err)
		}
	}
	// Only the part in cash is rounded: 199,999 to 200,000.
	split := []sales.RefundInput{
		{Method: pos.PaymentOnAccount, AmountCents: 200_000},
		{Method: pos.PaymentStoreCredit, AmountCents: 100_001},
		{Method: pos.PaymentCash, AmountCents: 200_000},
	}
	if got, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, split, half)); err != nil || got.RoundingCents != 1 {
		t.Errorf("CreateReturn() = rounding %d, %v; want 1", got.RoundingCents, err)
	}

	anonymous := f.mustSell(t, sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: rice, Quantity: "1"}}, Payments: paidWith(pos.PaymentNequi, 1_000_000),
	})
	var ve *sales.ValidationError
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(anonymous, refund(pos.PaymentStoreCredit, 1_000_000),
		back(anonymous.Items[0].Allocations[0].ID, "1", sales.DestinationRestock))); !errors.As(err, &ve) || ve.Field != "refunds[0].method" {
		t.Errorf("store credit without a customer error = %v, want one at refunds[0].method", err)
	}
	if _, err := sales.PreviewReturn(f.ctx, f.pool, f.tenantID, anonymous.ID, nil, []sales.ReturnItemInput{half}); !errors.As(err, &ve) || ve.Field != "items[0].allocation_id" {
		t.Errorf("stock of another sale error = %v, want one at items[0].allocation_id", err)
	}
}

func TestCashierReturnsWithASupervisor(t *testing.T) {
	const pin = "482159"
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := f.createProductAndPresentation(t, "Rice", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	one := sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: rice, Quantity: "1"}}, Payments: paidWith(pos.PaymentCash, 500_000),
	}
	ofOwner := f.mustSell(t, one)
	var cashier uuid.UUID
	f.inTenant(t, func(tx pgx.Tx, _ *store.Queries) error {
		var err error
		if cashier, err = auth.CreateUser(f.ctx, tx, f.tenantID, "Cashier", auth.RoleCashier); err != nil {
			return err
		}
		return auth.AssignPIN(f.ctx, tx, f.tenantID, f.ownerID, auth.RoleOwner, pin)
	})
	ctx := auth.WithPrincipal(f.ctx, auth.Principal{TenantID: f.tenantID, UserID: cashier, Role: auth.RoleCashier})
	byCashier := *f
	byCashier.ctx = ctx
	sale := byCashier.mustSell(t, one)
	in := f.returnInput(sale, refund(pos.PaymentCash, 500_000), back(sale.Items[0].Allocations[0].ID, "1", sales.DestinationRestock))

	// Like GET /sales/{id}, it does not even say that someone else's sale exists.
	other := f.returnInput(ofOwner, refund(pos.PaymentCash, 500_000), back(ofOwner.Items[0].Allocations[0].ID, "1", sales.DestinationRestock))
	other.Approval = &sales.SupervisorPIN{UserID: f.ownerID, PIN: pin}
	if _, _, err := sales.CreateReturn(ctx, f.pool, other); !errors.Is(err, sales.ErrNotFound) {
		t.Errorf("CreateReturn() of someone else's sale error = %v, want ErrNotFound", err)
	}
	if _, err := sales.PreviewReturn(ctx, f.pool, f.tenantID, ofOwner.ID, &cashier, other.Items); !errors.Is(err, sales.ErrNotFound) {
		t.Errorf("PreviewReturn() of someone else's sale error = %v, want ErrNotFound", err)
	}
	if _, err := sales.ListReturns(ctx, f.pool, f.tenantID, ofOwner.ID, &cashier); !errors.Is(err, sales.ErrNotFound) {
		t.Errorf("ListReturns() of someone else's sale error = %v, want ErrNotFound", err)
	}

	if _, _, err := sales.CreateReturn(ctx, f.pool, in); !errors.Is(err, sales.ErrReturnApprovalRequired) {
		t.Fatalf("CreateReturn() without approval error = %v, want ErrReturnApprovalRequired", err)
	}
	in.Approval = &sales.SupervisorPIN{UserID: f.ownerID, PIN: "111222"}
	invalid := in
	invalid.Reason = " "
	var ve *sales.ValidationError
	if _, _, err := sales.CreateReturn(ctx, f.pool, invalid); !errors.As(err, &ve) {
		t.Errorf("CreateReturn() without a reason error = %v, want a ValidationError before the PIN", err)
	}
	if _, _, err := sales.CreateReturn(ctx, f.pool, in); !errors.Is(err, auth.ErrInvalidPIN) {
		t.Fatalf("CreateReturn() with a wrong PIN error = %v, want ErrInvalidPIN", err)
	}
	f.inTenant(t, func(tx pgx.Tx, _ *store.Queries) error {
		var attempts int
		err := tx.QueryRow(f.ctx, "SELECT pin_failed_attempts FROM users WHERE tenant_id = $1 AND id = $2", f.tenantID, f.ownerID).Scan(&attempts)
		if attempts != 1 {
			t.Errorf("failed attempts = %d, want 1", attempts)
		}
		return err
	})
	in.Approval.PIN = pin
	got, _, err := sales.CreateReturn(ctx, f.pool, in)
	if err != nil || got.CreatedByName != "Cashier" || got.AuthorizedByName == nil || *got.AuthorizedByName != "Owner Test" {
		t.Errorf("CreateReturn() = %+v, %v; want it approved by the owner", got, err)
	}
	// A repeated request needs no PIN.
	in.Approval = nil
	if _, isNew, err := sales.CreateReturn(ctx, f.pool, in); err != nil || isNew {
		t.Errorf("repeated CreateReturn() = %t, %v; want the stored one", isNew, err)
	}
}

func TestReturnAfterLotTrackingChanged(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), true)
	product, rice := f.createProductAndPresentation(t, "Rice", 500_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, product, nil, 1_000, 1_000_000)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: rice, Quantity: "1"}}, Payments: paidWith(pos.PaymentNequi, 500_000),
	})
	f.inTenant(t, func(tx pgx.Tx, _ *store.Queries) error {
		_, err := tx.Exec(f.ctx, "UPDATE products SET requires_lot = true WHERE tenant_id = $1 AND id = $2", f.tenantID, product)
		return err
	})
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(sale, refund(pos.PaymentNequi, 500_000),
		back(sale.Items[0].Allocations[0].ID, "1", sales.DestinationRestock))); !errors.Is(err, inventory.ErrBatchRequired) {
		t.Errorf("CreateReturn() error = %v, want ErrBatchRequired", err)
	}
}

// monthsAhead begins transactions that read lot expiry as of two months from
// now, since a sale cannot take a lot that already expired and lots never change.
type monthsAhead struct {
	database.Beginner
	rewritten *bool
}

func (b monthsAhead) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := b.Beginner.Begin(ctx)
	return monthsAheadTx{tx, b.rewritten}, err
}

type monthsAheadTx struct {
	pgx.Tx
	rewritten *bool
}

func (tx monthsAheadTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	later := strings.ReplaceAll(sql, "business_date(now())", "business_date(now() + interval '2 months')")
	*tx.rewritten = *tx.rewritten || later != sql
	return tx.Tx.Query(ctx, later, args...)
}

func TestPreviewRejectsRestockingAnExpiredLot(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), true)
	product, pills := f.createProductAndPresentation(t, "Pills", 100_000, true, "excluido", num(0, -2), num(1000, -3), true)
	lot := f.createBatch(t, product, "SOON", time.Now().AddDate(0, 1, 0))
	f.addStock(t, product, &lot, 1_000, 1_000_000)
	sale := f.mustSell(t, sales.CreateSaleInput{
		Items: []sales.SaleItemInput{{PresentationID: pills, Quantity: "1"}}, Payments: paidWith(pos.PaymentNequi, 100_000),
	})
	allocation := sale.Items[0].Allocations[0].ID
	rewritten := false
	preview := func(destination sales.ReturnDestination) error {
		_, err := sales.PreviewReturn(f.ctx, monthsAhead{f.pool, &rewritten}, f.tenantID, sale.ID, nil,
			[]sales.ReturnItemInput{back(allocation, "1", destination)})
		return err
	}

	if err := preview(sales.DestinationRestock); !errors.Is(err, inventory.ErrBatchExpired) {
		t.Errorf("PreviewReturn() restocking an expired lot error = %v, want ErrBatchExpired", err)
	}
	if err := preview(sales.DestinationWriteoff); err != nil {
		t.Errorf("PreviewReturn() writing off an expired lot error = %v", err)
	}
	if !rewritten {
		t.Error("no query read the business date")
	}
}
