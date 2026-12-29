package sales_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
)

const supervisorPIN = "482159"

// asCashier returns f acting as a new cashier. Its owner can approve with
// supervisorPIN.
func (f *salesFixture) asCashier(t *testing.T) *salesFixture {
	t.Helper()
	cashier := *f
	if err := database.WithTenant(f.ctx, f.pool, f.tenantID, func(tx pgx.Tx) error {
		id, err := auth.CreateUser(f.ctx, tx, f.tenantID, "Cashier", auth.RoleCashier)
		if err != nil {
			return err
		}
		cashier.ctx = auth.WithPrincipal(f.ctx, auth.Principal{TenantID: f.tenantID, UserID: id, Role: auth.RoleCashier})
		return auth.AssignPIN(f.ctx, tx, f.tenantID, f.ownerID, auth.RoleOwner, supervisorPIN)
	}); err != nil {
		t.Fatalf("create cashier: %v", err)
	}
	return &cashier
}

func (f *salesFixture) sell(change func(*sales.CreateSaleInput), lines ...sales.SaleItemInput) (sales.SaleDetail, sales.CreateSaleInput, error) {
	in := sales.CreateSaleInput{ClientSaleID: uuid.New(), SessionID: f.sessionID, Items: lines}
	change(&in)
	detail, _, err := sales.CreateSale(f.ctx, f.pool, in)
	return detail, in, err
}

func pay(cents int64) []sales.PaymentInput {
	return []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: cents}}
}

func TestPercentDiscounts(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeResponsableIVA), false)
	_, taxed := f.createProductAndPresentation(t, "Soap", 119_000, true, "iva_19", num(1900, -2), num(1000, -3), false)
	_, plain := f.createProductAndPresentation(t, "Rice", 11_111, true, "excluido", num(0, -2), num(1000, -3), false)

	// 10% off the soap leaves 107,100, and 12.5% off 107,100 + 33,333 is
	// 17,554.125, which rounds to 17,554. The rice is three bags of 11,111.
	ten, half := "10", "12.5"
	sale, in, err := f.sell(func(in *sales.CreateSaleInput) {
		in.DiscountPercent = &half
		in.Payments = pay(107_100 + 33_333 - 17_554)
	}, sales.SaleItemInput{PresentationID: taxed, Quantity: "1", DiscountPercent: &ten}, sales.SaleItemInput{PresentationID: plain, Quantity: "3"})
	if err != nil {
		t.Fatalf("CreateSale() error = %v", err)
	}
	if sale.DiscountCents != 17_554 || sale.Items[0].DiscountCents != 11_900 || sale.Items[1].DiscountCents != 0 {
		t.Errorf("discounts = %d, %d and %d; want 17554, 11900 and 0", sale.DiscountCents, sale.Items[0].DiscountCents, sale.Items[1].DiscountCents)
	}
	if got := sale.Items[0].SaleDiscountCents + sale.Items[1].SaleDiscountCents; got != sale.DiscountCents {
		t.Errorf("shares add up to %d, want %d", got, sale.DiscountCents)
	}
	soap := sale.Items[0]
	if soap.ListPriceCents != 119_000 || soap.LineTotalCents != 107_100-soap.SaleDiscountCents || soap.TaxBaseCents+soap.TaxAmountCents != soap.LineTotalCents ||
		soap.TaxBaseCents != (soap.LineTotalCents*100+59)/119 {
		t.Errorf("soap = %+v, want its IVA over the discounted price", soap)
	}

	// A percentage off a line counts its quantity.
	bags, _, err := f.sell(func(in *sales.CreateSaleInput) { in.Payments = pay(30_000) },
		sales.SaleItemInput{PresentationID: plain, Quantity: "3", DiscountPercent: &ten})
	if err != nil || bags.Items[0].DiscountCents != 3_333 {
		t.Errorf("10%% off three bags = %+v, %v; want 3,333", bags.Items, err)
	}

	// A retry finds the same sale.
	again, created, err := sales.CreateSale(f.ctx, f.pool, in)
	if err != nil || created || again.ID != sale.ID {
		t.Errorf("repeated CreateSale() = %s, %t, %v; want the first sale", again.ID, created, err)
	}
}

// The sale is free, so only its discount is over what JSON numbers can hold.
func TestDiscountCannotExceedMaxMoney(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, luxury := f.createProductAndPresentation(t, "Luxury", sales.MaxMoneyCents, true, "excluido", num(0, -2), num(1000, -3), false)
	all := "100"
	one := sales.SaleItemInput{PresentationID: luxury, Quantity: "1"}
	free := func(in *sales.CreateSaleInput) { in.DiscountPercent = &all }

	if sale, _, err := f.sell(free, one); err != nil || sale.DiscountCents != sales.MaxMoneyCents {
		t.Fatalf("CreateSale() at the maximum = %d, %v; want %d off", sale.DiscountCents, err, sales.MaxMoneyCents)
	}
	_, _, saleErr := f.sell(free, one, one)
	_, _, lineErr := f.sell(func(*sales.CreateSaleInput) {}, sales.SaleItemInput{PresentationID: luxury, Quantity: "2", DiscountPercent: &all})
	for field, err := range map[string]error{"items": saleErr, "items[0].quantity": lineErr} {
		var ve *sales.ValidationError
		if !errors.As(err, &ve) || ve.Field != field {
			t.Errorf("CreateSale() error = %v, want a ValidationError at %s", err, field)
		}
	}
}

func TestExpectedTotal(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := f.createProductAndPresentation(t, "Rice", 100_100, true, "excluido", num(0, -2), num(1000, -3), false)
	line := sales.SaleItemInput{PresentationID: rice, Quantity: "1"}
	tendered := int64(100_000)
	cash := []sales.PaymentInput{{Method: pos.PaymentCash, AmountCents: 100_000, TenderedCents: &tendered}}

	// The cash is right for both totals, because it rounds to $50.
	old := int64(100_000)
	_, in, err := f.sell(func(in *sales.CreateSaleInput) { in.TotalCents, in.Payments = &old, cash }, line)
	var mismatch *sales.TotalMismatchError
	if !errors.As(err, &mismatch) || mismatch.TotalCents != 100_100 {
		t.Fatalf("CreateSale() error = %v, want a mismatch with 100100", err)
	}
	right := int64(100_100)
	in.TotalCents = &right
	if _, created, err := sales.CreateSale(f.ctx, f.pool, in); err != nil || !created {
		t.Errorf("CreateSale() with the right total = %t, %v", created, err)
	}
	// Once stored, a retry gets the sale whatever total it sends.
	in.TotalCents = &old
	if _, created, err := sales.CreateSale(f.ctx, f.pool, in); err != nil || created {
		t.Errorf("repeated CreateSale() = %t, %v; want the stored sale", created, err)
	}
}

func TestCashierDiscountLimit(t *testing.T) {
	owner := seedSalesFixture(t, openTestPool(t), string(pos.TaxRegimeNoResponsable), false)
	_, rice := owner.createProductAndPresentation(t, "Rice", 1_000_000, true, "excluido", num(0, -2), num(1000, -3), false)
	_, candy := owner.createProductAndPresentation(t, "Candy", 10_000, true, "excluido", num(0, -2), num(1000, -3), false)
	cashier := owner.asCashier(t)

	line := func(presentation uuid.UUID, discountCents int64) sales.SaleItemInput {
		return sales.SaleItemInput{PresentationID: presentation, Quantity: "1", DiscountCents: discountCents}
	}
	paid := func(cents int64) func(*sales.CreateSaleInput) {
		return func(in *sales.CreateSaleInput) { in.Payments = pay(cents) }
	}
	needsApproval := func(t *testing.T, change func(*sales.CreateSaleInput), lines ...sales.SaleItemInput) sales.CreateSaleInput {
		t.Helper()
		_, in, err := cashier.sell(change, lines...)
		if !errors.Is(err, sales.ErrApprovalRequired) {
			t.Fatalf("CreateSale() error = %v, want ErrApprovalRequired", err)
		}
		return in
	}
	allowed := func(t *testing.T, f *salesFixture, change func(*sales.CreateSaleInput), lines ...sales.SaleItemInput) {
		t.Helper()
		if sale, _, err := f.sell(change, lines...); err != nil || sale.AuthorizedBy != nil {
			t.Fatalf("CreateSale() = authorized by %v, %v; want no approval", sale.AuthorizedBy, err)
		}
	}

	t.Run("nothing without a limit", func(t *testing.T) {
		if limit, err := sales.DiscountLimit(owner.ctx, owner.pool, owner.tenantID); err != nil || limit != "0.00" {
			t.Fatalf("DiscountLimit() = %q, %v; want 0.00", limit, err)
		}
		allowed(t, cashier, paid(1_000_000), line(rice, 0))
		needsApproval(t, paid(999_999), line(rice, 1))
		allowed(t, owner, paid(0+1), line(rice, 999_999))
	})

	if limit, err := sales.SetDiscountLimit(owner.ctx, owner.pool, owner.tenantID, "10"); err != nil || limit != "10.00" {
		t.Fatalf("SetDiscountLimit() = %q, %v; want 10.00", limit, err)
	}
	ten, more := "10", "10.01"
	t.Run("up to the limit", func(t *testing.T) {
		allowed(t, cashier, paid(900_000), line(rice, 100_000))
		allowed(t, cashier, func(in *sales.CreateSaleInput) { in.DiscountPercent, in.Payments = &ten, pay(909_000) }, line(rice, 0), line(candy, 0))
	})
	t.Run("over the limit", func(t *testing.T) {
		needsApproval(t, paid(899_999), line(rice, 100_001))
		needsApproval(t, func(in *sales.CreateSaleInput) { in.DiscountPercent, in.Payments = &more, pay(899_900) }, line(rice, 0))
		// The candy is 1% of the sale, but it is free.
		needsApproval(t, paid(1_000_000), line(rice, 0), line(candy, 10_000))
	})
	t.Run("with a supervisor", func(t *testing.T) {
		in := needsApproval(t, paid(500_000), line(rice, 500_000))
		in.Approval = &sales.SupervisorPIN{UserID: owner.ownerID, PIN: "111222"}
		if _, _, err := sales.CreateSale(cashier.ctx, cashier.pool, in); !errors.Is(err, auth.ErrInvalidPIN) {
			t.Fatalf("CreateSale() with a wrong PIN error = %v, want ErrInvalidPIN", err)
		}
		// The rejected attempts kept nothing, so the same sale goes through.
		in.Approval.PIN = supervisorPIN
		sale, created, err := sales.CreateSale(cashier.ctx, cashier.pool, in)
		if err != nil || !created || sale.AuthorizedBy == nil || *sale.AuthorizedBy != owner.ownerID {
			t.Fatalf("CreateSale() = %t, authorized by %v, %v; want the owner", created, sale.AuthorizedBy, err)
		}
	})
	t.Run("an invalid discount is not a PIN attempt", func(t *testing.T) {
		attempts := func() (n int32) {
			t.Helper()
			if err := database.WithTenant(owner.ctx, owner.pool, owner.tenantID, func(tx pgx.Tx) error {
				return tx.QueryRow(owner.ctx, "SELECT pin_failed_attempts FROM users WHERE tenant_id = $1 AND id = $2", owner.tenantID, owner.ownerID).Scan(&n)
			}); err != nil {
				t.Fatal(err)
			}
			return n
		}
		sellWrongPIN := func(change func(*sales.CreateSaleInput), item sales.SaleItemInput) error {
			_, _, err := cashier.sell(func(in *sales.CreateSaleInput) {
				in.Payments = pay(500_000)
				in.Approval = &sales.SupervisorPIN{UserID: owner.ownerID, PIN: "111222"}
				change(in)
			}, item)
			return err
		}
		none := func(*sales.CreateSaleInput) {}
		tooMuch := "100.01"
		before := attempts()
		for field, err := range map[string]error{
			"discount_percent":          sellWrongPIN(func(in *sales.CreateSaleInput) { in.DiscountPercent = &tooMuch }, line(rice, 0)),
			"discount_cents":            sellWrongPIN(func(in *sales.CreateSaleInput) { in.DiscountCents = -1 }, line(rice, 0)),
			"items[0].discount_percent": sellWrongPIN(none, sales.SaleItemInput{PresentationID: rice, Quantity: "1", DiscountCents: 1, DiscountPercent: &ten}),
			"items[0].discount_cents":   sellWrongPIN(none, line(rice, sales.MaxMoneyCents+1)),
		} {
			var ve *sales.ValidationError
			if !errors.As(err, &ve) || ve.Field != field {
				t.Errorf("CreateSale() error = %v, want a ValidationError at %s", err, field)
			}
		}
		if got := attempts(); got != before {
			t.Errorf("failed PIN attempts = %d after invalid discounts, want %d", got, before)
		}
		// The same PIN does count once the sale is valid.
		if err := sellWrongPIN(none, line(rice, 500_000)); !errors.Is(err, auth.ErrInvalidPIN) {
			t.Fatalf("CreateSale() with a wrong PIN error = %v, want ErrInvalidPIN", err)
		}
		if got := attempts(); got != before+1 {
			t.Errorf("failed PIN attempts = %d, want %d", got, before+1)
		}
	})
	t.Run("an admin has no limit", func(t *testing.T) {
		admin := *cashier
		principal, _ := auth.PrincipalFromContext(cashier.ctx)
		principal.Role = auth.RoleAdmin
		admin.ctx = auth.WithPrincipal(cashier.ctx, principal)
		allowed(t, &admin, paid(500_000), line(rice, 500_000))
	})
	t.Run("a percentage exactly at the limit", func(t *testing.T) {
		_, cheese := owner.createProductAndPresentation(t, "Cheese", 1_645_000, true, "excluido", num(0, -2), num(1000, -3), false)
		_, ham := owner.createProductAndPresentation(t, "Ham", 225_000, true, "excluido", num(0, -2), num(1000, -3), false)
		_, oil := owner.createProductAndPresentation(t, "Oil", 450_000, true, "excluido", num(0, -2), num(1000, -3), false)
		if _, err := sales.SetDiscountLimit(owner.ctx, owner.pool, owner.tenantID, "5"); err != nil {
			t.Fatal(err)
		}
		five := "5"
		total := int64(54_285 + 315_225 + 1_350_000)
		allowed(t, cashier, func(in *sales.CreateSaleInput) { in.DiscountPercent, in.Payments = &five, pay(total-85_976) },
			sales.SaleItemInput{PresentationID: cheese, Quantity: "0.033"}, sales.SaleItemInput{PresentationID: ham, Quantity: "1.401"},
			sales.SaleItemInput{PresentationID: oil, Quantity: "3"})
	})
	t.Run("any other problem comes first", func(t *testing.T) {
		if err := database.WithTenant(owner.ctx, owner.pool, owner.tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(owner.ctx, "UPDATE products SET allow_negative_stock = false WHERE tenant_id = $1 AND name = 'Candy'", owner.tenantID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var insufficient *inventory.InsufficientStockError
		if _, _, err := cashier.sell(paid(5_000), line(candy, 5_000)); !errors.As(err, &insufficient) {
			t.Errorf("CreateSale() without stock error = %v, want InsufficientStockError", err)
		}
		if _, _, err := cashier.sell(paid(1), line(rice, 500_000)); !errors.Is(err, sales.ErrPaymentMismatch) {
			t.Errorf("CreateSale() error = %v, want ErrPaymentMismatch", err)
		}
	})
	t.Run("invalid limit", func(t *testing.T) {
		var ve *sales.ValidationError
		if _, err := sales.SetDiscountLimit(owner.ctx, owner.pool, owner.tenantID, "100.01"); !errors.As(err, &ve) || ve.Field != "cashier_limit_percent" {
			t.Errorf("SetDiscountLimit() error = %v, want one at cashier_limit_percent", err)
		}
	})
}
