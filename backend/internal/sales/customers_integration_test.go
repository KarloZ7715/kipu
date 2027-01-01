package sales_test

import (
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/customers"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/reports"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const customerDocument = "1012345678"

// customerFixture is a business with a privacy contact and one product in stock.
func customerFixture(t *testing.T) (f *salesFixture, presentationID uuid.UUID) {
	t.Helper()
	f = seedSalesFixture(t, openTestPool(t), "responsable_iva", false)
	if _, err := customers.SetPrivacyContact(f.ctx, f.pool, f.tenantID, "privacy@example.com"); err != nil {
		t.Fatalf("SetPrivacyContact() error = %v", err)
	}
	productID, presentationID := f.createProductAndPresentation(
		t, "Soap", 119_000, true, "iva_19", num(19, 0), num(1, 0), false)
	f.addStock(t, productID, nil, 1_000_000, 50_000_000_000)
	return f, presentationID
}

func (f *salesFixture) principal(t *testing.T) auth.Principal {
	t.Helper()
	p, ok := auth.PrincipalFromContext(f.ctx)
	if !ok {
		t.Fatal("no principal")
	}
	return p
}

func (f *salesFixture) createCustomer(t *testing.T) uuid.UUID {
	t.Helper()
	email := "buyer@example.com"
	c, err := customers.CreateCustomer(f.ctx, f.pool, f.principal(t), customers.CreateInput{
		DocumentType: "cc", DocumentNumber: customerDocument, Name: "Test Buyer", Email: &email,
		Authorization: customers.Authorization{
			DataBasis: customers.BasisConsent, DataPurpose: customers.PurposeInvoicing,
			PolicyVersion: customers.CurrentCustomerNoticeVersion,
		},
	})
	if err != nil {
		t.Fatalf("CreateCustomer() error = %v", err)
	}
	return c.ID
}

func (f *salesFixture) saleTo(customerID, presentationID uuid.UUID, method pos.PaymentMethod) sales.CreateSaleInput {
	paid := int64(238_000)
	if method == pos.PaymentCash {
		paid += pos.RoundCash50Delta(paid)
	}
	return sales.CreateSaleInput{
		ClientSaleID: uuid.New(), SessionID: f.sessionID, CustomerID: &customerID,
		Items:    []sales.SaleItemInput{{PresentationID: presentationID, Quantity: "2"}},
		Payments: paidWith(method, paid),
	}
}

func (f *salesFixture) sellNow(t *testing.T, in sales.CreateSaleInput) sales.SaleDetail {
	t.Helper()
	sale, _, err := sales.CreateSale(f.ctx, f.pool, in)
	if err != nil {
		t.Fatalf("CreateSale() error = %v", err)
	}
	return sale
}

func (f *salesFixture) getSale(t *testing.T, id uuid.UUID) sales.SaleDetail {
	t.Helper()
	sale, err := sales.GetSale(f.ctx, f.pool, f.tenantID, id, nil)
	if err != nil {
		t.Fatalf("GetSale() error = %v", err)
	}
	return sale
}

func (f *salesFixture) buyerRows(t *testing.T, customerID uuid.UUID) int {
	t.Helper()
	var n int
	f.inTenant(t, func(tx pgx.Tx, _ *store.Queries) error {
		return tx.QueryRow(f.ctx, `SELECT count(*) FROM sale_buyers b
JOIN sales s ON s.tenant_id = b.tenant_id AND s.id = b.sale_id
WHERE b.tenant_id = $1 AND s.customer_id = $2`, f.tenantID, customerID).Scan(&n)
	})
	return n
}

// figures is everything money related that a suppression must leave alone.
type figures struct {
	sales    reports.SalesReport
	products reports.ProductSalesPage
	drawer   store.SumSessionCashRow
	list     sales.SalePage
	details  []sales.SaleDetail
}

func (f *salesFixture) figures(t *testing.T, saleIDs ...uuid.UUID) figures {
	t.Helper()
	var today string
	var out figures
	f.inTenant(t, func(tx pgx.Tx, q *store.Queries) error {
		var err error
		if out.drawer, err = q.SumSessionCash(f.ctx, store.SumSessionCashParams{TenantID: f.tenantID, SessionID: f.sessionID}); err != nil {
			return err
		}
		return tx.QueryRow(f.ctx, "SELECT business_date(now())::text").Scan(&today)
	})
	period := reports.Period{From: today, To: today}
	var err error
	if out.sales, err = reports.Sales(f.ctx, f.pool, f.tenantID, period); err != nil {
		t.Fatalf("reports.Sales() error = %v", err)
	}
	if out.products, err = reports.Products(f.ctx, f.pool, f.tenantID, period, reports.SortQuantity, reports.Page{Limit: 50}); err != nil {
		t.Fatalf("reports.Products() error = %v", err)
	}
	if out.list, err = sales.ListSales(f.ctx, f.pool, f.tenantID, sales.ListSalesFilter{Limit: 50}); err != nil {
		t.Fatalf("ListSales() error = %v", err)
	}
	for _, id := range saleIDs {
		sale := f.getSale(t, id)
		sale.BuyerIDType, sale.BuyerIDNumber, sale.BuyerName, sale.BuyerEmail, sale.BuyerSuppressed = nil, nil, nil, nil, false
		out.details = append(out.details, sale)
	}
	return out
}

func TestSuppressionKeepsSalesReturnsCashAndReports(t *testing.T) {
	f, soap := customerFixture(t)
	p := f.principal(t)
	customerID := f.createCustomer(t)

	cashInput := f.saleTo(customerID, soap, pos.PaymentCash)
	inCash := f.sellNow(t, cashInput)
	byNequi := f.sellNow(t, f.saleTo(customerID, soap, pos.PaymentNequi))
	if inCash.BuyerName == nil || *inCash.BuyerName != "Test Buyer" || inCash.BuyerSuppressed {
		t.Fatalf("sale buyer = %v, suppressed = %t, want the customer", inCash.BuyerName, inCash.BuyerSuppressed)
	}

	part := back(inCash.Items[0].Allocations[0].ID, "1", sales.DestinationRestock)
	if _, _, err := sales.CreateReturn(f.ctx, f.pool,
		f.returnInput(inCash, refund(pos.PaymentCash, f.due(t, inCash, part).Due.CashCents), part)); err != nil {
		t.Fatalf("CreateReturn() error = %v", err)
	}

	// A correction does not rewrite what the receipts printed.
	name := "Corrected Buyer"
	profile, err := customers.UpdateCustomer(f.ctx, f.pool, p, customerID, customers.UpdateInput{Name: &name})
	if err != nil {
		t.Fatalf("UpdateCustomer() error = %v", err)
	}
	if profile.Name != name || profile.SaleCount != 2 ||
		!slices.Equal(profile.History[0].ChangedFields, []string{"name"}) {
		t.Fatalf("profile = %+v, want the new name, 2 sales, and the corrected field", profile)
	}
	if got := f.getSale(t, inCash.ID); got.BuyerName == nil || *got.BuyerName != "Test Buyer" {
		t.Errorf("buyer of a past sale = %v, want the name on its receipt", got.BuyerName)
	}

	export, err := customers.ExportCustomer(f.ctx, f.pool, p, customerID)
	if err != nil {
		t.Fatalf("ExportCustomer() error = %v", err)
	}
	if len(export.Sales) != 2 || len(export.Sales[0].Returns)+len(export.Sales[1].Returns) != 1 {
		t.Fatalf("export sales = %+v, want 2 sales and 1 return", export.Sales)
	}

	before := f.figures(t, inCash.ID, byNequi.ID)
	if err := customers.SuppressCustomer(f.ctx, f.pool, p, customerID, customers.ReasonRequested); err != nil {
		t.Fatalf("SuppressCustomer() error = %v", err)
	}
	if after := f.figures(t, inCash.ID, byNequi.ID); !reflect.DeepEqual(after, before) {
		t.Errorf("figures after suppression = %+v, want %+v", after, before)
	}

	for _, id := range []uuid.UUID{inCash.ID, byNequi.ID} {
		got := f.getSale(t, id)
		if !got.BuyerSuppressed || got.BuyerName != nil || got.BuyerIDNumber != nil || got.BuyerEmail != nil {
			t.Errorf("sale %s after suppression = %+v, want a suppressed buyer", id, got)
		}
	}
	if n := f.buyerRows(t, customerID); n != 0 {
		t.Errorf("sale_buyers of the customer = %d, want 0", n)
	}

	// The retry of a sale the client never heard back about still replays.
	replay, created, err := sales.CreateSale(f.ctx, f.pool, cashInput)
	if err != nil || created || replay.ID != inCash.ID || !replay.BuyerSuppressed {
		t.Errorf("CreateSale(retry) = %s, created %t, %v; want the stored sale", replay.ID, created, err)
	}
	if _, _, err := sales.CreateSale(f.ctx, f.pool, f.saleTo(customerID, soap, pos.PaymentCash)); !errors.Is(err, sales.ErrCustomerNotFound) {
		t.Errorf("CreateSale(suppressed customer) error = %v, want ErrCustomerNotFound", err)
	}

	_, getErr := customers.GetCustomer(f.ctx, f.pool, f.tenantID, customerID)
	_, lookupErr := customers.LookupByDocument(f.ctx, f.pool, f.tenantID, "cc", customerDocument)
	_, exportErr := customers.ExportCustomer(f.ctx, f.pool, p, customerID)
	suppressErr := customers.SuppressCustomer(f.ctx, f.pool, p, customerID, customers.ReasonRevoked)
	for _, err := range []error{getErr, lookupErr, exportErr, suppressErr} {
		if !errors.Is(err, customers.ErrNotFound) {
			t.Errorf("error after suppression = %v, want ErrNotFound", err)
		}
	}

	rest := back(byNequi.Items[0].Allocations[0].ID, "2", sales.DestinationRestock)
	if _, _, err := sales.CreateReturn(f.ctx, f.pool,
		f.returnInput(byNequi, refund(pos.PaymentNequi, 238_000), rest)); err != nil {
		t.Errorf("CreateReturn(after suppression) error = %v", err)
	}
	var drawer store.SumSessionCashRow
	f.inTenant(t, func(_ pgx.Tx, q *store.Queries) error {
		drawer, err = q.SumSessionCash(f.ctx, store.SumSessionCashParams{TenantID: f.tenantID, SessionID: f.sessionID})
		return err
	})
	expected := 10_000_000 + drawer.SalesCents + drawer.InCents - drawer.OutCents - drawer.RefundCents
	if _, err := cash.Close(f.ctx, f.pool, f.sessionID, cash.Count{CashCents: expected}); err != nil {
		t.Errorf("cash.Close() error = %v", err)
	}

	// The document is free for the same person to authorize again.
	if again := f.createCustomer(t); again == customerID {
		t.Errorf("recreated customer reuses the suppressed row %s", again)
	}
}

func TestACustomerWithADebtIsNotSuppressed(t *testing.T) {
	f, soap := customerFixture(t)
	p := f.principal(t)
	customerID := f.createCustomer(t)
	sale := f.sellNow(t, f.saleTo(customerID, soap, pos.PaymentOnAccount))

	err := customers.SuppressCustomer(f.ctx, f.pool, p, customerID, customers.ReasonRequested)
	if !errors.Is(err, customers.ErrHasBalance) {
		t.Fatalf("SuppressCustomer(debtor) error = %v, want ErrHasBalance", err)
	}
	if n := f.buyerRows(t, customerID); n != 1 {
		t.Errorf("sale_buyers after a refused suppression = %d, want 1", n)
	}

	all := back(sale.Items[0].Allocations[0].ID, "2", sales.DestinationRestock)
	if _, _, err := sales.CreateReturn(f.ctx, f.pool,
		f.returnInput(sale, refund(pos.PaymentOnAccount, 238_000), all)); err != nil {
		t.Fatalf("CreateReturn() error = %v", err)
	}
	if err := customers.SuppressCustomer(f.ctx, f.pool, p, customerID, customers.ReasonRequested); err != nil {
		t.Errorf("SuppressCustomer(paid) error = %v", err)
	}
}

// Whatever the order, no buyer survives a suppression.
func TestSalesRacingASuppressionLeaveNoBuyer(t *testing.T) {
	f, soap := customerFixture(t)
	p := f.principal(t)

	for range 5 {
		customerID := f.createCustomer(t)
		var (
			wg                  sync.WaitGroup
			sale                sales.SaleDetail
			saleErr, supressErr error
		)
		wg.Go(func() {
			sale, _, saleErr = sales.CreateSale(f.ctx, f.pool, f.saleTo(customerID, soap, pos.PaymentCash))
		})
		wg.Go(func() {
			supressErr = customers.SuppressCustomer(f.ctx, f.pool, p, customerID, customers.ReasonRequested)
		})
		wg.Wait()

		if supressErr != nil {
			t.Fatalf("SuppressCustomer() error = %v", supressErr)
		}
		switch {
		case saleErr == nil:
			if got := f.getSale(t, sale.ID); !got.BuyerSuppressed || got.BuyerName != nil {
				t.Errorf("sale that won the race = %+v, want a suppressed buyer", got)
			}
		case !errors.Is(saleErr, sales.ErrCustomerNotFound):
			t.Fatalf("CreateSale() error = %v, want nil or ErrCustomerNotFound", saleErr)
		}
		if n := f.buyerRows(t, customerID); n != 0 {
			t.Errorf("sale_buyers after the race = %d, want 0", n)
		}
	}
}

func TestSaleBuyersAreWrittenWithTheirSaleAndDeletedBySuppression(t *testing.T) {
	f, soap := customerFixture(t)
	customerID := f.createCustomer(t)
	sale := f.sellNow(t, f.saleTo(customerID, soap, pos.PaymentCash))
	anonymousInput := f.saleTo(customerID, soap, pos.PaymentCash)
	anonymousInput.CustomerID = nil
	anonymous := f.sellNow(t, anonymousInput)

	insert := `INSERT INTO sale_buyers (tenant_id, sale_id, document_type, document_number, name)
VALUES ($1, $2, 'cc', '1012345678', 'Someone Else')`
	for _, tt := range []struct {
		name, sql, constraint string
		saleID                uuid.UUID
	}{
		{"delete while active", "DELETE FROM sale_buyers WHERE tenant_id = $1 AND sale_id = $2", "sale_buyers_deleted_by_suppression", sale.ID},
		{"buyer of an anonymous sale", insert, "sale_buyers_need_customer", anonymous.ID},
		{"buyer added later", insert, "sale_buyers_written_with_sale", sale.ID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var pgErr *pgconn.PgError
			tx, err := f.pool.Begin(f.ctx)
			if err != nil {
				t.Fatalf("begin: %v", err)
			}
			defer func() { _ = tx.Rollback(f.ctx) }()
			if _, err := tx.Exec(f.ctx, "SELECT set_config('app.current_tenant_id', $1, true)", f.tenantID.String()); err != nil {
				t.Fatalf("set tenant: %v", err)
			}

			_, err = tx.Exec(f.ctx, tt.sql, f.tenantID, tt.saleID)
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != tt.constraint {
				t.Errorf("error = %v, want constraint %s", err, tt.constraint)
			}
		})
	}
}

// A suppressed customer can never buy again, so credit given to them is lost,
// or spent by whoever records it.
func TestStoreCreditNeedsACustomerWhoIsNotSuppressed(t *testing.T) {
	f, soap := customerFixture(t)
	customerID := f.createCustomer(t)
	credited := f.sellNow(t, f.saleTo(customerID, soap, pos.PaymentNequi))
	kept := f.sellNow(t, f.saleTo(customerID, soap, pos.PaymentNequi))
	unit := func(sale sales.SaleDetail) sales.ReturnItemInput {
		return back(sale.Items[0].Allocations[0].ID, "1", sales.DestinationRestock)
	}

	recorded := f.returnInput(credited, refund(pos.PaymentStoreCredit, 119_000), unit(credited))
	if _, _, err := sales.CreateReturn(f.ctx, f.pool, recorded); err != nil {
		t.Fatalf("CreateReturn(store credit) error = %v", err)
	}
	if err := customers.SuppressCustomer(f.ctx, f.pool, f.principal(t), customerID, customers.ReasonRequested); err != nil {
		t.Fatalf("SuppressCustomer() error = %v", err)
	}

	var invalid *sales.ValidationError
	_, _, err := sales.CreateReturn(f.ctx, f.pool, f.returnInput(kept, refund(pos.PaymentStoreCredit, 119_000), unit(kept)))
	if !errors.As(err, &invalid) || invalid.Field != "refunds[0].method" {
		t.Errorf("CreateReturn(store credit, suppressed) error = %v, want a refunds[0].method error", err)
	}
	// A repeated request still answers what was recorded before.
	if _, created, err := sales.CreateReturn(f.ctx, f.pool, recorded); err != nil || created {
		t.Errorf("CreateReturn(retry) created %t, error = %v, want the stored return", created, err)
	}
	// Money still goes back, as it was paid or in cash.
	if _, _, err := sales.CreateReturn(f.ctx, f.pool,
		f.returnInput(kept, refund(pos.PaymentNequi, 119_000), unit(kept))); err != nil {
		t.Errorf("CreateReturn(nequi) error = %v", err)
	}
	cashDue := f.due(t, kept, unit(kept)).Due.CashCents
	if _, _, err := sales.CreateReturn(f.ctx, f.pool,
		f.returnInput(kept, refund(pos.PaymentCash, cashDue), unit(kept))); err != nil {
		t.Errorf("CreateReturn(cash) error = %v", err)
	}
}
