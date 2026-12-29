package sales_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/sales"
	"github.com/KarloZ7715/kipu/backend/internal/users"
)

// A reprint must show the sale as it was, whatever changed since.
func TestSaleKeepsWhatItsReceiptPrints(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), "no_responsable", false)
	productID, soap := f.createProductAndPresentation(t, "Soap", 200_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, productID, nil, 10_000, 1_000_000_000)

	sold, _, err := sales.CreateSale(f.ctx, f.pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: soap, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 200_000}},
	})
	if err != nil {
		t.Fatalf("CreateSale: %v", err)
	}
	registers, err := cash.ListRegisters(f.ctx, f.pool, f.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if sold.CashierName != "Owner Test" || sold.RegisterCode != registers[0].Code {
		t.Errorf("cashier, register = %q, %q; want Owner Test, %q", sold.CashierName, sold.RegisterCode, registers[0].Code)
	}
	if s := sold.Seller; s.LegalName != "Kipu Sales Test SAS" || s.DocumentType != "nit" || s.VerificationDigit == nil ||
		s.TaxRegime != "no_responsable" || s.IsSimpleRegime {
		t.Errorf("seller = %+v", s)
	}

	newName := "Another Name"
	if _, err := users.Update(f.ctx, f.pool, f.ownerID, users.Change{FullName: &newName}); err != nil {
		t.Fatalf("rename user: %v", err)
	}
	if _, err := cash.UpdateRegister(f.ctx, f.pool, f.tenantID, f.registerID, cash.RegisterInput{
		Code: "OTHER-9", Name: "Other", IsActive: true,
	}); err != nil {
		t.Fatalf("rename register: %v", err)
	}
	digit, _ := fiscal.CheckDigit("800197268")
	if _, err := fiscal.CorrectIdentity(f.ctx, f.pool, fiscal.Identity{
		PersonType: "legal", DocumentType: "nit", DocumentNumber: "800197268", VerificationDigit: &digit,
	}, "Mistyped"); err != nil {
		t.Fatalf("correct identity: %v", err)
	}

	again, err := sales.GetSale(f.ctx, f.pool, f.tenantID, sold.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, sold) {
		t.Errorf("sale after the changes = %+v\nwant %+v", again, sold)
	}
}

func TestSaleSellerKeepsTheSimpleRegime(t *testing.T) {
	f := seedSalesFixture(t, openTestPool(t), "no_responsable", false)
	productID, soap := f.createProductAndPresentation(t, "Soap", 200_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, productID, nil, 10_000, 1_000_000_000)

	setSimpleRegime := func(simple bool) {
		t.Helper()
		history, err := fiscal.ListProfiles(f.ctx, f.pool, f.tenantID)
		if err != nil {
			t.Fatalf("list profiles: %v", err)
		}
		p := history.Profiles[0]
		if _, err := fiscal.CorrectProfile(f.ctx, f.pool, p.ID, "legal", fiscal.Situation{
			LegalName:           p.LegalName,
			TaxRegime:           p.TaxRegime,
			IsSimpleRegime:      simple,
			RUTResponsibilities: p.RutResponsibilities,
			InvoicingObligation: p.InvoicingObligation,
			IssuanceMode:        p.IssuanceMode,
		}); err != nil {
			t.Fatalf("correct profile: %v", err)
		}
	}

	setSimpleRegime(true)
	sold, _, err := sales.CreateSale(f.ctx, f.pool, sales.CreateSaleInput{
		ClientSaleID: uuid.New(),
		SessionID:    f.sessionID,
		Items:        []sales.SaleItemInput{{PresentationID: soap, Quantity: "1"}},
		Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 200_000}},
	})
	if err != nil {
		t.Fatalf("CreateSale: %v", err)
	}
	if !sold.Seller.IsSimpleRegime {
		t.Errorf("seller of a new sale = %+v, want the simple regime", sold.Seller)
	}

	setSimpleRegime(false)
	again, err := sales.GetSale(f.ctx, f.pool, f.tenantID, sold.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Seller.IsSimpleRegime {
		t.Errorf("seller after leaving the simple regime = %+v, want it unchanged", again.Seller)
	}
}

func TestListSales(t *testing.T) {
	pool := openTestPool(t)
	f := seedSalesFixture(t, pool, "no_responsable", false)
	other := seedSalesFixture(t, pool, "no_responsable", false)
	productID, soap := f.createProductAndPresentation(t, "Soap", 200_000, true, "excluido", num(0, -2), num(1000, -3), false)
	f.addStock(t, productID, nil, 10_000, 1_000_000_000)

	bogota, err := time.LoadLocation("America/Bogota")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(bogota)
	day := time.Date(now.Year(), now.Month(), now.Day()-3, 0, 0, 0, 0, bogota)
	dayText, nextText := day.Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly)

	// Numbers 1 to 4, sold out of order around the midnights of day.
	for _, at := range []time.Time{
		day.AddDate(0, 0, 1),                   // 1: the next day starts
		day.AddDate(0, 0, 1).Add(-time.Second), // 2: last second of day
		day.Add(-time.Second),                  // 3: the day before
		day,                                    // 4: day starts
	} {
		if _, _, err := sales.CreateSale(f.ctx, pool, sales.CreateSaleInput{
			ClientSaleID: uuid.New(),
			SessionID:    f.sessionID,
			OccurredAt:   &at,
			Items:        []sales.SaleItemInput{{PresentationID: soap, Quantity: "1"}},
			Payments:     []sales.PaymentInput{{Method: pos.PaymentNequi, AmountCents: 200_000}},
		}); err != nil {
			t.Fatalf("CreateSale(%s): %v", at, err)
		}
	}

	two, nine := int64(2), int64(9)
	tests := []struct {
		name   string
		filter sales.ListSalesFilter
		want   []int64
		total  int64
	}{
		{"all, newest first", sales.ListSalesFilter{}, []int64{1, 2, 4, 3}, 4},
		{"one day in Colombia", sales.ListSalesFilter{DateFrom: dayText, DateTo: dayText}, []int64{2, 4}, 2},
		{"from a day", sales.ListSalesFilter{DateFrom: nextText}, []int64{1}, 1},
		{"until a day", sales.ListSalesFilter{DateTo: dayText}, []int64{2, 4, 3}, 3},
		{"number", sales.ListSalesFilter{SaleNumber: &two}, []int64{2}, 1},
		{"number and another day", sales.ListSalesFilter{SaleNumber: &two, DateFrom: nextText}, nil, 0},
		{"unknown number", sales.ListSalesFilter{SaleNumber: &nine}, nil, 0},
		{"second page", sales.ListSalesFilter{Limit: 3, Offset: 3}, []int64{3}, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, err := sales.ListSales(f.ctx, pool, f.tenantID, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			var got []int64
			for _, s := range page.Items {
				got = append(got, s.SaleNumber)
				if s.CashierName != "Owner Test" || s.RegisterCode == "" || s.LineCount != 1 || s.TotalCents != 200_000 {
					t.Errorf("summary = %+v", s)
				}
			}
			if !slices.Equal(got, tt.want) || page.Total != tt.total {
				t.Errorf("ListSales() = %v of %d, want %v of %d", got, page.Total, tt.want, tt.total)
			}
		})
	}

	t.Run("another business", func(t *testing.T) {
		page, err := sales.ListSales(other.ctx, pool, other.tenantID, sales.ListSalesFilter{})
		if err != nil || len(page.Items) != 0 || page.Total != 0 {
			t.Errorf("ListSales() of another business = %+v, %v; want none", page, err)
		}
	})

	for field, filter := range map[string]sales.ListSalesFilter{
		"date_from": {DateFrom: nextText, DateTo: dayText},
		"date_to":   {DateTo: "2026-02-31"},
		"limit":     {Limit: 201},
		"offset":    {Offset: -1},
	} {
		t.Run("invalid "+field, func(t *testing.T) {
			_, err := sales.ListSales(f.ctx, pool, f.tenantID, filter)
			var invalid *sales.ValidationError
			if !errors.As(err, &invalid) || invalid.Field != field {
				t.Errorf("ListSales(%+v) error = %v, want a ValidationError at %s", filter, err, field)
			}
		})
	}
}
