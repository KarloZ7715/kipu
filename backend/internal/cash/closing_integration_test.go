package cash_test

import (
	"context"
	"errors"
	"math/big"
	"os"
	"reflect"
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
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const openingCents = 10_000_000

// shop is a business with an open session and one product that costs $20,000.
type shop struct {
	pool           *pgxpool.Pool
	ctx            context.Context
	tenantID       uuid.UUID
	ownerID        uuid.UUID
	registerID     uuid.UUID
	sessionID      uuid.UUID
	presentationID uuid.UUID
}

// newShop commits, so it leaves a test tenant in the database.
func newShop(t *testing.T) *shop {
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

	dv := int16(8)
	business, err := signup.CreateBusiness(t.Context(), pool, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType: "nit", DocumentNumber: "900123456", VerificationDigit: &dv,
			LegalName: "Closing Test", TaxRegime: "no_responsable",
		},
		OwnerName: "Owner", OwnerEmail: "owner-" + uuid.NewString() + "@example.com",
	})
	if err != nil {
		t.Fatalf("CreateBusiness() error = %v", err)
	}
	s := &shop{pool: pool, tenantID: business.TenantID, ownerID: business.OwnerID}
	s.ctx = auth.WithPrincipal(t.Context(), auth.Principal{TenantID: s.tenantID, UserID: s.ownerID, FullName: "Owner", Role: auth.RoleOwner})

	registers, err := cash.ListRegisters(s.ctx, pool, s.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	s.registerID = registers[0].ID
	s.sessionID = s.open(t)

	if err := database.WithTenant(s.ctx, pool, s.tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		number := func(n int64) pgtype.Numeric { return pgtype.Numeric{Int: big.NewInt(n), Valid: true} }
		product, err := q.CreateProduct(s.ctx, store.CreateProductParams{
			TenantID: s.tenantID, Name: "Rice", BaseUnit: "unit", MinStock: number(0),
		})
		if err != nil {
			return err
		}
		presentation, err := q.CreatePresentation(s.ctx, store.CreatePresentationParams{
			TenantID: s.tenantID, ProductID: product.ID, Name: "Unit", ConversionFactor: number(1),
			SalePriceCents: 2_000_000, PriceIncludesTax: true, TaxType: "excluido", TaxRate: number(0),
		})
		s.presentationID = presentation.ID
		return err
	}); err != nil {
		t.Fatalf("create product: %v", err)
	}
	return s
}

func (s *shop) open(t *testing.T) uuid.UUID {
	t.Helper()
	register, err := cash.OpenSession(s.ctx, s.pool, s.registerID, openingCents)
	if err != nil {
		t.Fatalf("OpenSession() error = %v", err)
	}
	return *register.SessionID
}

// sale sells one unit, less a discount on its line and another on the whole
// sale, with the given payments.
func (s *shop) sale(db database.Beginner, lineCents, saleCents int64, payments ...sales.PaymentInput) error {
	_, _, err := sales.CreateSale(s.ctx, db, sales.CreateSaleInput{
		ClientSaleID: uuid.New(), SessionID: s.sessionID, DiscountCents: saleCents,
		Items:    []sales.SaleItemInput{{PresentationID: s.presentationID, Quantity: "1", DiscountCents: lineCents}},
		Payments: payments,
	})
	return err
}

func cashPayment(cents, tenderedCents int64) sales.PaymentInput {
	return sales.PaymentInput{Method: pos.PaymentCash, AmountCents: cents, TenderedCents: &tenderedCents}
}

func TestClosingAddsUp(t *testing.T) {
	s := newShop(t)
	reference := "M123"
	steps := []error{
		// The change must not count: the drawer keeps $20,000 of the $50,000.
		s.sale(s.pool, 0, 0, cashPayment(2_000_000, 5_000_000)),
		// A mixed sale of $19,975: $10,000 by Nequi, and $9,975 rounded to $10,000.
		s.sale(s.pool, 0, 2_500, sales.PaymentInput{Method: pos.PaymentNequi, AmountCents: 1_000_000, ReferenceCode: &reference},
			cashPayment(1_000_000, 1_000_000)),
		s.sale(s.pool, 100_000, 0, sales.PaymentInput{Method: pos.PaymentDebitCard, AmountCents: 1_900_000}),
	}
	_, err := cash.PutIn(s.ctx, s.pool, s.sessionID, cash.Deposit{ID: uuid.New(), AmountCents: 300_000, Reason: "Change"})
	steps = append(steps, err)
	_, err = cash.Withdraw(s.ctx, s.pool, s.sessionID, cash.Withdrawal{ID: uuid.New(), AmountCents: 1_200_000, Reason: "Delivery"})
	if err := errors.Join(append(steps, err)...); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// $100,000 + $20,000 + $10,000 + $3,000 - $12,000.
	const expected = openingCents + 2_000_000 + 1_000_000 + 300_000 - 1_200_000
	open, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
	if err != nil {
		t.Fatalf("GetReport() error = %v", err)
	}
	if want := (cash.CashTotals{OpeningCents: openingCents, SalesCents: 3_000_000, InCents: 300_000, OutCents: 1_200_000, ExpectedCents: expected}); open.Cash != want {
		t.Errorf("cash of the open session = %+v, want %+v", open.Cash, want)
	}
	if open.Session.ClosedAt != nil || open.Session.ExpectedCashCents != nil || open.Session.DiscrepancyCents != nil {
		t.Errorf("open session = %+v, want no result yet", open.Session)
	}
	if want := (cash.SalesTotals{SaleCount: 3, TotalCents: 5_897_500, CashRoundingCents: 2_500, DiscountCents: 102_500}); open.Sales != want {
		t.Errorf("sales = %+v, want %+v", open.Sales, want)
	}
	if len(open.DigitalPayments) != 2 || open.DigitalPayments[1].Method != "nequi" || *open.DigitalPayments[1].ReferenceCode != reference {
		t.Errorf("digital payments = %+v, want the card and Nequi with its reference", open.DigitalPayments)
	}
	if len(open.Movements) != 2 || open.Movements[0].MovementType != "cash_in" || open.Movements[1].MovementType != "cash_out" {
		t.Errorf("movements = %+v, want the deposit and the withdrawal", open.Movements)
	}

	note := " Short because of a wrong change "
	closing, err := cash.Close(s.ctx, s.pool, s.sessionID, cash.Count{CashCents: expected - 50_000, Note: &note})
	if err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if len(closing.Payments) != 2 || closing.Payments[0] != (cash.PaymentTotal{Method: "debit_card", PaymentCount: 1, TotalCents: 1_900_000}) ||
		closing.Payments[1] != (cash.PaymentTotal{Method: "nequi", PaymentCount: 1, TotalCents: 1_000_000}) {
		t.Errorf("closing payments = %+v, want every method except cash", closing.Payments)
	}

	closed, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
	if err != nil {
		t.Fatalf("GetReport() error = %v", err)
	}
	if got := closed.Session; got.ClosedAt == nil || *got.ExpectedCashCents != expected || *got.CountedCashCents != expected-50_000 || *got.DiscrepancyCents != -50_000 {
		t.Errorf("closed session = %+v, want $500 missing from %d", got, expected)
	}
	if got := breakdown(closed.Cash); got != *closed.Session.ExpectedCashCents || closed.Cash.ExpectedCents != got {
		t.Errorf("closed cash = %+v adding up to %d, want the stored %d", closed.Cash, got, *closed.Session.ExpectedCashCents)
	}
	if closed.Cash != open.Cash || len(closed.Notes) != 1 || closed.Notes[0].Note != "Short because of a wrong change" {
		t.Errorf("closed report = %+v, want the same cash and the note", closed)
	}
}

// breakdown adds up the parts of c, without its ExpectedCents.
func breakdown(c cash.CashTotals) int64 {
	return c.OpeningCents + c.SalesCents + c.InCents - c.OutCents - c.RefundCents
}

func TestClosedReportKeepsStoredExpectedCash(t *testing.T) {
	s := newShop(t)
	if err := s.sale(s.pool, 0, 0, cashPayment(2_000_000, 2_000_000)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// A closed session cannot change, so close it with a result that its sales
	// do not add up to, as one computed by an earlier formula would be.
	const stored = openingCents + 2_000_000 + 777
	if err := database.WithTenant(s.ctx, s.pool, s.tenantID, func(tx pgx.Tx) error {
		return store.New(tx).CloseCashSession(s.ctx, store.CloseCashSessionParams{
			TenantID: s.tenantID, ID: s.sessionID, ExpectedCashCents: stored, CountedCashCents: stored, ClosedBy: s.ownerID,
		})
	}); err != nil {
		t.Fatalf("close: %v", err)
	}

	report, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
	if err != nil {
		t.Fatalf("GetReport() error = %v", err)
	}
	if report.Cash.ExpectedCents != stored || *report.Session.ExpectedCashCents != stored {
		t.Errorf("expected cash = %d and %d, want the stored %d", report.Cash.ExpectedCents, *report.Session.ExpectedCashCents, stored)
	}
}

// opening + cash sales + cash in - cash out - cash returns, to the peso.
func TestClosingWithReturnsAddsUp(t *testing.T) {
	s := newShop(t)
	inCash := int64(1_200_000)
	sale, _, err := sales.CreateSale(s.ctx, s.pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(), SessionID: s.sessionID,
		Items: []sales.SaleItemInput{{PresentationID: s.presentationID, Quantity: "1"}},
		Payments: []sales.PaymentInput{
			{Method: pos.PaymentNequi, AmountCents: 800_000},
			{Method: pos.PaymentCash, AmountCents: inCash, TenderedCents: &inCash},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cash.PutIn(s.ctx, s.pool, s.sessionID, cash.Deposit{ID: uuid.New(), AmountCents: 300_000, Reason: "Change"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cash.Withdraw(s.ctx, s.pool, s.sessionID, cash.Withdrawal{ID: uuid.New(), AmountCents: 150_000, Reason: "Bank"}); err != nil {
		t.Fatal(err)
	}
	// A third of $ 20.000 is $ 6.660, and $ 6.650 in cash.
	if _, _, err := sales.CreateReturn(s.ctx, s.pool, sales.CreateReturnInput{
		ID: uuid.New(), SaleID: sale.ID, SessionID: s.sessionID, Kind: sales.ReturnPartial, Reason: "Damaged",
		Items:   []sales.ReturnItemInput{{AllocationID: sale.Items[0].Allocations[0].ID, Quantity: "0.333", Destination: sales.DestinationRestock}},
		Refunds: []sales.RefundInput{{Method: pos.PaymentCash, AmountCents: 665_000}},
	}); err != nil {
		t.Fatalf("CreateReturn() error = %v", err)
	}

	const expected = openingCents + 1_200_000 + 300_000 - 150_000 - 665_000
	if _, err := cash.Close(s.ctx, s.pool, s.sessionID, cash.Count{CashCents: expected}); err != nil {
		t.Fatal(err)
	}
	report, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	want := cash.CashTotals{
		OpeningCents: openingCents, SalesCents: 1_200_000, InCents: 300_000, OutCents: 150_000, RefundCents: 665_000, ExpectedCents: expected,
	}
	if report.Cash != want || *report.Session.ExpectedCashCents != expected || *report.Session.DiscrepancyCents != 0 {
		t.Errorf("report = %+v, %+v; want %+v without a discrepancy", report.Session, report.Cash, want)
	}
}

// Yesterday's closing never changes: the money leaves today's session.
func TestReturnTakesCashFromTheOpenSession(t *testing.T) {
	s := newShop(t)
	sell := func() sales.SaleDetail {
		tendered := int64(2_000_000)
		sale, _, err := sales.CreateSale(s.ctx, s.pool, sales.CreateSaleInput{
			ClientSaleID: uuid.New(), SessionID: s.sessionID,
			Items:    []sales.SaleItemInput{{PresentationID: s.presentationID, Quantity: "1"}},
			Payments: []sales.PaymentInput{{Method: pos.PaymentCash, AmountCents: 2_000_000, TenderedCents: &tendered}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return sale
	}
	sale, voided := sell(), sell()
	yesterday := s.sessionID
	if _, err := cash.Close(s.ctx, s.pool, yesterday, cash.Count{CashCents: openingCents + 3_990_000}); err != nil {
		t.Fatal(err)
	}
	before, err := cash.GetReport(s.ctx, s.pool, s.tenantID, yesterday)
	if err != nil {
		t.Fatal(err)
	}

	s.sessionID = s.open(t)
	// Voids follow the same rule as returns.
	if _, _, err := sales.CreateReturn(s.ctx, s.pool, sales.CreateReturnInput{
		ID: uuid.New(), SaleID: voided.ID, SessionID: s.sessionID, Kind: sales.ReturnVoid, Reason: "Wrong sale",
		Items:   []sales.ReturnItemInput{{AllocationID: voided.Items[0].Allocations[0].ID, Quantity: "1", Destination: sales.DestinationRestock}},
		Refunds: []sales.RefundInput{{Method: pos.PaymentCash, AmountCents: 2_000_000}},
	}); err != nil {
		t.Fatalf("void error = %v", err)
	}
	giveBack := func(quantity string, method pos.PaymentMethod, cents int64) {
		t.Helper()
		if _, _, err := sales.CreateReturn(s.ctx, s.pool, sales.CreateReturnInput{
			ID: uuid.New(), SaleID: sale.ID, SessionID: s.sessionID, Kind: sales.ReturnPartial, Reason: "Damaged",
			Items:   []sales.ReturnItemInput{{AllocationID: sale.Items[0].Allocations[0].ID, Quantity: quantity, Destination: sales.DestinationWriteoff}},
			Refunds: []sales.RefundInput{{Method: method, AmountCents: cents}},
		}); err != nil {
			t.Fatalf("CreateReturn() error = %v", err)
		}
	}
	giveBack("0.75", pos.PaymentCash, 1_500_000)
	giveBack("0.25", pos.PaymentNequi, 500_000)

	closing, err := cash.Close(s.ctx, s.pool, s.sessionID, cash.Count{CashCents: openingCents - 3_500_000})
	if err != nil {
		t.Fatal(err)
	}
	if len(closing.Payments) != 0 || len(closing.Refunds) != 1 || closing.Refunds[0] != (cash.PaymentTotal{Method: "nequi", PaymentCount: 1, TotalCents: 500_000}) {
		t.Errorf("closing = %+v, want only the Nequi refund: the cash one reveals the expected cash", closing)
	}
	today, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if today.Cash.RefundCents != 3_500_000 || *today.Session.ExpectedCashCents != openingCents-3_500_000 || *today.Session.DiscrepancyCents != 0 || len(today.Refunds) != 2 {
		t.Errorf("report = %+v, want 35,000 less in the drawer", today)
	}
	after, err := cash.GetReport(s.ctx, s.pool, s.tenantID, yesterday)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("yesterday's report = %+v, %v; want %+v", after, err, before)
	}
}

func TestClosingIsFinal(t *testing.T) {
	s := newShop(t)
	if _, err := cash.AddNote(s.ctx, s.pool, s.sessionID, "Too early"); !errors.Is(err, cash.ErrSessionNotClosed) {
		t.Errorf("note on an open session error = %v, want ErrSessionNotClosed", err)
	}

	note := "First"
	count := cash.Count{CashCents: openingCents, Note: &note}
	first, err := cash.Close(s.ctx, s.pool, s.sessionID, count)
	if err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	// A retry after a lost answer gets the same closing and adds nothing, not
	// even a different note.
	retried := "Changed on retry"
	again, err := cash.Close(s.ctx, s.pool, s.sessionID, cash.Count{CashCents: openingCents, Note: &retried})
	if err != nil || !again.Session.ClosedAt.Equal(*first.Session.ClosedAt) {
		t.Errorf("repeated Close() = %+v, %v; want the first closing", again, err)
	}
	asOther := auth.WithPrincipal(s.ctx, auth.Principal{TenantID: s.tenantID, UserID: uuid.New(), Role: auth.RoleCashier})
	if _, err := cash.Close(asOther, s.pool, s.sessionID, count); !errors.Is(err, cash.ErrSessionClosed) {
		t.Errorf("Close() by someone else error = %v, want ErrSessionClosed", err)
	}
	other := count
	other.CashCents++
	if _, err := cash.Close(s.ctx, s.pool, s.sessionID, other); !errors.Is(err, cash.ErrSessionClosed) {
		t.Errorf("Close() with another count error = %v, want ErrSessionClosed", err)
	}
	if _, err := cash.PutIn(s.ctx, s.pool, s.sessionID, cash.Deposit{ID: uuid.New(), AmountCents: 1, Reason: "Late"}); !errors.Is(err, cash.ErrSessionClosed) {
		t.Errorf("PutIn() error = %v, want ErrSessionClosed", err)
	}
	if _, err := cash.AddNote(s.ctx, s.pool, s.sessionID, "Second"); err != nil {
		t.Errorf("AddNote() error = %v", err)
	}
	report, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Notes) != 2 || report.Notes[0].Note != "First" || report.Notes[1].Note != "Second" || report.Notes[1].CreatedByName != "Owner" {
		t.Errorf("notes = %+v, want First and Second", report.Notes)
	}
	if *report.Session.CountedCashCents != openingCents {
		t.Errorf("counted = %d, want the first count", *report.Session.CountedCashCents)
	}

	if _, err := cash.Close(s.ctx, s.pool, uuid.New(), count); !errors.Is(err, cash.ErrSessionNotFound) {
		t.Errorf("Close() of an unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestSimultaneousClosings(t *testing.T) {
	s := newShop(t)
	closeWith := func(db database.Beginner, cents int64) error {
		_, err := cash.Close(s.ctx, db, s.sessionID, cash.Count{CashCents: cents})
		return err
	}
	expected := func(t *testing.T) int64 {
		t.Helper()
		report, err := cash.GetReport(s.ctx, s.pool, s.tenantID, s.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if report.Session.ExpectedCashCents == nil {
			t.Fatal("the session is still open")
		}
		if sum := breakdown(report.Cash); *report.Session.ExpectedCashCents != sum {
			t.Errorf("stored expected cash = %d, but its sales and movements add up to %d",
				*report.Session.ExpectedCashCents, sum)
		}
		return *report.Session.ExpectedCashCents
	}

	t.Run("a sale in progress enters the closing", func(t *testing.T) {
		if err := simultaneously(s.ctx, t, s.pool,
			func(tx pgx.Tx) error { return s.sale(tx, 0, 0, cashPayment(2_000_000, 2_000_000)) },
			func() error { return closeWith(s.pool, 0) }); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if got := expected(t); got != openingCents+2_000_000 {
			t.Errorf("expected cash = %d, want it to include the sale", got)
		}
	})

	s.sessionID = s.open(t)
	t.Run("the closing is not dated before a sale it waited for", func(t *testing.T) {
		// The closing transaction starts before the sale's, so now() would date
		// the closing before the sale.
		closeTx, err := s.pool.Begin(s.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = closeTx.Rollback(context.WithoutCancel(s.ctx)) }()
		if err := simultaneously(s.ctx, t, s.pool,
			func(tx pgx.Tx) error { return s.sale(tx, 0, 0, cashPayment(2_000_000, 2_000_000)) },
			func() error { return closeWith(closeTx, 0) }); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if err := closeTx.Commit(s.ctx); err != nil {
			t.Fatal(err)
		}
		var soldAt, closedAt time.Time
		if err := database.WithTenant(s.ctx, s.pool, s.tenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(s.ctx, `
				SELECT sa.received_at, cs.closed_at
				FROM sales AS sa
				JOIN cash_register_sessions AS cs ON cs.tenant_id = sa.tenant_id AND cs.id = sa.session_id
				WHERE sa.tenant_id = $1 AND sa.session_id = $2`, s.tenantID, s.sessionID).Scan(&soldAt, &closedAt)
		}); err != nil {
			t.Fatal(err)
		}
		if closedAt.Before(soldAt) {
			t.Errorf("closed_at = %v, before the sale's received_at %v", closedAt, soldAt)
		}
	})

	s.sessionID = s.open(t)
	t.Run("a sale during the closing is rejected", func(t *testing.T) {
		if err := simultaneously(s.ctx, t, s.pool,
			func(tx pgx.Tx) error { return closeWith(tx, 0) },
			func() error { return s.sale(s.pool, 0, 0, cashPayment(2_000_000, 2_000_000)) }); !errors.Is(err, sales.ErrSessionClosed) {
			t.Fatalf("CreateSale() error = %v, want ErrSessionClosed", err)
		}
		if got := expected(t); got != openingCents {
			t.Errorf("expected cash = %d, want only the opening", got)
		}
	})

	s.sessionID = s.open(t)
	t.Run("two counts", func(t *testing.T) {
		if err := simultaneously(s.ctx, t, s.pool,
			func(tx pgx.Tx) error { return closeWith(tx, 1) },
			func() error { return closeWith(s.pool, 2) }); !errors.Is(err, cash.ErrSessionClosed) {
			t.Fatalf("second Close() error = %v, want ErrSessionClosed", err)
		}
	})
}
