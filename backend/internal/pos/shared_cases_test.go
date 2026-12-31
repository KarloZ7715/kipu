package pos

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// The cases of testdata/pricing_cases.json also run against the frontend, in
// frontend/src/lib/pos-math.test.ts: both must compute the same sale.

type sharedLine struct {
	QtyMilli         int64   `json:"qty_milli,string"`
	UnitPriceCents   int64   `json:"unit_price_cents,string"`
	TaxType          TaxType `json:"tax_type"`
	TaxRateBps       int64   `json:"tax_rate_bps,string"`
	PriceIncludesTax bool    `json:"price_includes_tax"`
	DiscountCents    int64   `json:"discount_cents,string"`
}

type sharedLineTotals struct {
	TaxRateBps        int64 `json:"tax_rate_bps,string"`
	GrossCents        int64 `json:"gross_cents,string"`
	SaleDiscountCents int64 `json:"sale_discount_cents,string"`
	TaxBaseCents      int64 `json:"tax_base_cents,string"`
	TaxAmountCents    int64 `json:"tax_amount_cents,string"`
	LineTotalCents    int64 `json:"line_total_cents,string"`
}

type sharedCases struct {
	Sales []struct {
		Name              string       `json:"name"`
		Regime            TaxRegime    `json:"regime"`
		Lines             []sharedLine `json:"lines"`
		SaleDiscountCents int64        `json:"sale_discount_cents,string"`
		Want              struct {
			SubtotalCents int64              `json:"subtotal_cents,string"`
			TaxTotalCents int64              `json:"tax_total_cents,string"`
			TotalCents    int64              `json:"total_cents,string"`
			Lines         []sharedLineTotals `json:"lines"`
		} `json:"want"`
		WantError string `json:"want_error"`
	} `json:"sales"`
	SalePercentages []struct {
		Name       string       `json:"name"`
		Lines      []sharedLine `json:"lines"`
		PercentBps int64        `json:"percent_bps,string"`
		WantCents  int64        `json:"want_cents,string"`
		WantError  string       `json:"want_error"`
	} `json:"sale_percentages"`
	DiscountLimits []struct {
		Name              string       `json:"name"`
		Lines             []sharedLine `json:"lines"`
		SaleDiscountCents int64        `json:"sale_discount_cents,string"`
		LimitBps          int64        `json:"limit_bps,string"`
		Want              bool         `json:"want"`
	} `json:"discount_limits"`
	CashRounding []struct {
		AmountCents    int64 `json:"amount_cents,string"`
		WantDeltaCents int64 `json:"want_delta_cents,string"`
	} `json:"cash_rounding"`
}

var sharedErrors = map[string]error{
	"":                   nil,
	"invalid_tax_regime": ErrInvalidTaxRegime,
	"invalid_tax_type":   ErrInvalidTaxType,
	"invalid_tax_rate":   ErrInvalidTaxRate,
	"invalid_quantity":   ErrInvalidQuantity,
	"invalid_amount":     ErrInvalidAmount,
	"amount_overflow":    ErrAmountOverflow,
	"empty_sale":         ErrEmptySale,
	"discount_too_large": ErrDiscountTooLarge,
}

// checkSharedError reports whether err is the one named, and if there is none.
func checkSharedError(t *testing.T, err error, name string) (ok bool) {
	t.Helper()
	want, known := sharedErrors[name]
	if !known {
		t.Fatalf("unknown error %q in the table", name)
	}
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
	return err == nil
}

func sharedLines(lines []sharedLine) []LineInput {
	out := make([]LineInput, len(lines))
	for i, l := range lines {
		out[i] = LineInput(l)
	}
	return out
}

func TestSharedPricingCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/pricing_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases sharedCases
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Sales) == 0 || len(cases.SalePercentages) == 0 || len(cases.DiscountLimits) == 0 || len(cases.CashRounding) == 0 {
		t.Fatal("a section of the table is empty")
	}

	for _, tt := range cases.Sales {
		t.Run("sale/"+tt.Name, func(t *testing.T) {
			got, err := CalculateDiscountedSale(tt.Regime, sharedLines(tt.Lines), tt.SaleDiscountCents)
			if !checkSharedError(t, err, tt.WantError) {
				return
			}
			if got.SubtotalCents != tt.Want.SubtotalCents || got.TaxTotalCents != tt.Want.TaxTotalCents || got.TotalCents != tt.Want.TotalCents {
				t.Errorf("totals = (%d, %d, %d), want (%d, %d, %d)", got.SubtotalCents, got.TaxTotalCents, got.TotalCents,
					tt.Want.SubtotalCents, tt.Want.TaxTotalCents, tt.Want.TotalCents)
			}
			if len(got.Lines) != len(tt.Want.Lines) {
				t.Fatalf("got %d lines, want %d", len(got.Lines), len(tt.Want.Lines))
			}
			for i, line := range got.Lines {
				if line.TaxType != tt.Lines[i].TaxType {
					t.Errorf("line %d tax type = %q, want %q", i, line.TaxType, tt.Lines[i].TaxType)
				}
				gotLine := sharedLineTotals{
					line.TaxRateBps, line.GrossCents, line.SaleDiscountCents,
					line.TaxBaseCents, line.TaxAmountCents, line.LineTotalCents,
				}
				if gotLine != tt.Want.Lines[i] {
					t.Errorf("line %d = %+v, want %+v", i, gotLine, tt.Want.Lines[i])
				}
			}
		})
	}

	for _, tt := range cases.SalePercentages {
		t.Run("percentage/"+tt.Name, func(t *testing.T) {
			got, err := SalePercentCents(sharedLines(tt.Lines), tt.PercentBps)
			if checkSharedError(t, err, tt.WantError) && got != tt.WantCents {
				t.Errorf("SalePercentCents() = %d, want %d", got, tt.WantCents)
			}
		})
	}

	for _, tt := range cases.DiscountLimits {
		t.Run("limit/"+tt.Name, func(t *testing.T) {
			lines := sharedLines(tt.Lines)
			totals, err := CalculateDiscountedSale(TaxRegimeNoResponsable, lines, tt.SaleDiscountCents)
			if err != nil {
				t.Fatal(err)
			}
			if got := WithinDiscountLimit(lines, totals, tt.LimitBps); got != tt.Want {
				t.Errorf("WithinDiscountLimit() = %t, want %t", got, tt.Want)
			}
		})
	}

	for _, tt := range cases.CashRounding {
		if got := RoundCash50Delta(tt.AmountCents); got != tt.WantDeltaCents {
			t.Errorf("RoundCash50Delta(%d) = %d, want %d", tt.AmountCents, got, tt.WantDeltaCents)
		}
	}
}
