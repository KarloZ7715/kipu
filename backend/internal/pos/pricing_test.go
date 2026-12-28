package pos

import (
	"errors"
	"math"
	"testing"
)

func TestCalculateSale(t *testing.T) {
	tests := []struct {
		name         string
		regime       TaxRegime
		lines        []LineInput
		wantSubtotal int64
		wantTax      int64
		wantTotal    int64
		wantLines    []LineTotals
	}{
		{
			name:   "IVA 19% included in shelf price",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				{QtyMilli: 1_000, UnitPriceCents: 1_190_000, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: true},
			},
			wantSubtotal: 1_000_000,
			wantTax:      190_000,
			wantTotal:    1_190_000,
			wantLines: []LineTotals{
				{TaxType: TaxIVA19, TaxRateBps: 1900, GrossCents: 1_190_000, TaxBaseCents: 1_000_000, TaxAmountCents: 190_000, LineTotalCents: 1_190_000},
			},
		},
		{
			name:   "IVA 19% excluded from unit price",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				{QtyMilli: 3_000, UnitPriceCents: 1_000_000, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: false},
			},
			wantSubtotal: 3_000_000,
			wantTax:      570_000,
			wantTotal:    3_570_000,
		},
		{
			name:   "IVA 19% included preserves base plus tax equals total on non-exact division",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				// 10000 cents ($100 COP) / 1.19 = 8403.3613... -> base 8403, tax 1597
				{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: true},
			},
			wantSubtotal: 8_403,
			wantTax:      1_597,
			wantTotal:    10_000,
		},
		{
			name:   "IVA 5% included and excluido mixed sale",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				{QtyMilli: 2_000, UnitPriceCents: 105_000, TaxType: TaxIVA5, TaxRateBps: 500, PriceIncludesTax: true},
				{QtyMilli: 1_000, UnitPriceCents: 50_000, TaxType: TaxExcluido, TaxRateBps: 0, PriceIncludesTax: true},
				{QtyMilli: 1_000, UnitPriceCents: 80_000, TaxType: TaxExento, TaxRateBps: 0, PriceIncludesTax: false},
			},
			wantSubtotal: 330_000,
			wantTax:      10_000,
			wantTotal:    340_000,
		},
		{
			name:   "fractional weight quantity 0.375 kg with half-up line rounding",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				// 0.375 * 1001 = 375.375 -> 375 cents; tax 19% = 71.25 -> 71 cents
				{QtyMilli: 375, UnitPriceCents: 1_001, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: false},
			},
			wantSubtotal: 375,
			wantTax:      71,
			wantTotal:    446,
		},
		{
			name:   "half-up tie rounds up at exact .5",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				// 0.500 * 101 = 50.5 -> 51 cents; tax 5% of 51 = 2.55 -> 3 cents
				{QtyMilli: 500, UnitPriceCents: 101, TaxType: TaxIVA5, TaxRateBps: 500, PriceIncludesTax: false},
			},
			wantSubtotal: 51,
			wantTax:      3,
			wantTotal:    54,
		},
		{
			name:   "non-VAT-liable tenant zeroes IVA 19% and 5% but keeps INC",
			regime: TaxRegimeNoResponsable,
			lines: []LineInput{
				{QtyMilli: 1_000, UnitPriceCents: 1_190_000, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: true},
				{QtyMilli: 1_000, UnitPriceCents: 100_000, TaxType: TaxIVA5, TaxRateBps: 500, PriceIncludesTax: false},
				{QtyMilli: 1_000, UnitPriceCents: 108_000, TaxType: TaxINC, TaxRateBps: 800, PriceIncludesTax: true},
			},
			wantSubtotal: 1_390_000,
			wantTax:      8_000,
			wantTotal:    1_398_000,
			wantLines: []LineTotals{
				{TaxType: TaxIVA19, TaxRateBps: 0, GrossCents: 1_190_000, TaxBaseCents: 1_190_000, TaxAmountCents: 0, LineTotalCents: 1_190_000},
				{TaxType: TaxIVA5, TaxRateBps: 0, GrossCents: 100_000, TaxBaseCents: 100_000, TaxAmountCents: 0, LineTotalCents: 100_000},
				{TaxType: TaxINC, TaxRateBps: 800, GrossCents: 108_000, TaxBaseCents: 100_000, TaxAmountCents: 8_000, LineTotalCents: 108_000},
			},
		},
		{
			name:   "INC tax excluded at maximum rate boundary",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: TaxINC, TaxRateBps: RateScale, PriceIncludesTax: false},
			},
			wantSubtotal: 10_000,
			wantTax:      10_000,
			wantTotal:    20_000,
		},
		{
			name:   "large wholesale line within int64 range",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				// 100,000 units at $500,000 COP (50,000,000 cents) = 5e12 cents
				{QtyMilli: 100_000_000, UnitPriceCents: 50_000_000, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: false},
			},
			wantSubtotal: 5_000_000_000_000,
			wantTax:      950_000_000_000,
			wantTotal:    5_950_000_000_000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CalculateSale(tt.regime, tt.lines)
			if err != nil {
				t.Fatalf("CalculateSale() unexpected error: %v", err)
			}
			if len(got.Lines) != len(tt.lines) {
				t.Fatalf("len(Lines) = %d, want %d", len(got.Lines), len(tt.lines))
			}
			if got.SubtotalCents != tt.wantSubtotal || got.TaxTotalCents != tt.wantTax || got.TotalCents != tt.wantTotal {
				t.Fatalf("CalculateSale() totals = (sub:%d, tax:%d, total:%d), want (%d, %d, %d)",
					got.SubtotalCents, got.TaxTotalCents, got.TotalCents,
					tt.wantSubtotal, tt.wantTax, tt.wantTotal)
			}
			if got.SubtotalCents+got.TaxTotalCents != got.TotalCents {
				t.Fatalf("invariant broken: subtotal %d + tax %d != total %d",
					got.SubtotalCents, got.TaxTotalCents, got.TotalCents)
			}
			for i, wantLine := range tt.wantLines {
				if got.Lines[i] != wantLine {
					t.Fatalf("line %d = %+v, want %+v", i, got.Lines[i], wantLine)
				}
			}
		})
	}
}

func TestCalculateSaleErrors(t *testing.T) {
	validLine := LineInput{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: TaxExcluido, TaxRateBps: 0}

	tests := []struct {
		name    string
		regime  TaxRegime
		lines   []LineInput
		wantErr error
	}{
		{name: "invalid regime", regime: "other", lines: []LineInput{validLine}, wantErr: ErrInvalidTaxRegime},
		{name: "empty lines", regime: TaxRegimeResponsableIVA, lines: nil, wantErr: ErrEmptySale},
		{
			name:    "zero quantity",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 0, UnitPriceCents: 10_000, TaxType: TaxExcluido}},
			wantErr: ErrInvalidQuantity,
		},
		{
			name:    "negative price",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 1_000, UnitPriceCents: -1, TaxType: TaxExcluido}},
			wantErr: ErrInvalidAmount,
		},
		{
			name:    "unknown tax type",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: "unknown"}},
			wantErr: ErrInvalidTaxType,
		},
		{
			name:    "excluido with non-zero rate",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: TaxExcluido, TaxRateBps: 500}},
			wantErr: ErrInvalidTaxRate,
		},
		{
			name:    "iva_19 with wrong rate",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: TaxIVA19, TaxRateBps: 500}},
			wantErr: ErrInvalidTaxRate,
		},
		{
			name:    "inc with zero rate",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 1_000, UnitPriceCents: 10_000, TaxType: TaxINC, TaxRateBps: 0}},
			wantErr: ErrInvalidTaxRate,
		},
		{
			name:    "line product overflows int64",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 99_999_999_999_999, UnitPriceCents: 50_000_000_000, TaxType: TaxExcluido}},
			wantErr: ErrAmountOverflow,
		},
		{
			name:    "line base plus tax overflows int64",
			regime:  TaxRegimeResponsableIVA,
			lines:   []LineInput{{QtyMilli: 1_000, UnitPriceCents: math.MaxInt64, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: false}},
			wantErr: ErrAmountOverflow,
		},
		{
			name:   "sale total accumulation overflows int64",
			regime: TaxRegimeResponsableIVA,
			lines: []LineInput{
				{QtyMilli: 1_000, UnitPriceCents: math.MaxInt64 / 2, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: false},
				{QtyMilli: 1_000, UnitPriceCents: math.MaxInt64 / 2, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: false},
			},
			wantErr: ErrAmountOverflow,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := CalculateSale(tt.regime, tt.lines)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("CalculateSale() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestRoundCash50Delta(t *testing.T) {
	tests := []struct {
		amount int64
		want   int64
	}{
		{amount: 0, want: 0},
		{amount: -500, want: 0},
		{amount: 2_000, want: 3_000},      // $20 COP -> rounds up to $50 COP (never $0)
		{amount: 2_499, want: 2_501},      // $24.99 COP -> rounds up to $50 COP
		{amount: 2_500, want: 2_500},      // $25 COP -> $50 COP
		{amount: 5_000, want: 0},          // $50 COP exact
		{amount: 1_232_000, want: -2_000}, // $12,320 -> $12,300
		{amount: 1_232_499, want: -2_499}, // $12,324.99 -> $12,300
		{amount: 1_232_500, want: 2_500},  // $12,325 -> $12,350 (half-up)
		{amount: 1_234_000, want: 1_000},  // $12,340 -> $12,350
		{amount: 1_235_000, want: 0},      // $12,350 exact
	}

	for _, tt := range tests {
		if got := RoundCash50Delta(tt.amount); got != tt.want {
			t.Errorf("RoundCash50Delta(%d) = %d, want %d", tt.amount, got, tt.want)
		}
	}
}

func TestValidatePayments(t *testing.T) {
	tests := []struct {
		name        string
		totalCents  int64
		payments    []PaymentInput
		wantSummary PaymentSummary
		wantErr     error
	}{
		{
			name:       "cash only with rounding up (+20 COP)",
			totalCents: 1_003_000, // $10,030
			payments: []PaymentInput{
				{Method: PaymentCash, AmountCents: 1_005_000}, // $10,050
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    1_005_000,
				CashPaidCents:     1_005_000,
				NonCashPaidCents:  0,
				CashRoundingCents: 2_000,
			},
		},
		{
			name:       "cash only with rounding down (-20 COP)",
			totalCents: 1_002_000, // $10,020
			payments: []PaymentInput{
				{Method: PaymentCash, AmountCents: 1_000_000}, // $10,000
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    1_000_000,
				CashPaidCents:     1_000_000,
				NonCashPaidCents:  0,
				CashRoundingCents: -2_000,
			},
		},
		{
			name:       "multiple cash payments sum cleanly with positive minimum rounding",
			totalCents: 2_000, // $20 COP -> rounds up to $50 COP
			payments: []PaymentInput{
				{Method: PaymentCash, AmountCents: 2_000},
				{Method: PaymentCash, AmountCents: 3_000},
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    5_000,
				CashPaidCents:     5_000,
				NonCashPaidCents:  0,
				CashRoundingCents: 3_000,
			},
		},
		{
			name:       "digital only requires exact amount with zero rounding",
			totalCents: 1_003_000, // $10,030
			payments: []PaymentInput{
				{Method: PaymentNequi, AmountCents: 500_000},
				{Method: PaymentDaviplata, AmountCents: 200_000},
				{Method: PaymentBreB, AmountCents: 103_000},
				{Method: PaymentDebitCard, AmountCents: 100_000},
				{Method: PaymentCreditCard, AmountCents: 100_000},
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    1_003_000,
				CashPaidCents:     0,
				NonCashPaidCents:  1_003_000,
				CashRoundingCents: 0,
			},
		},
		{
			name:       "mixed payment rounds only the remaining cash portion",
			totalCents: 1_003_000, // $10,030
			payments: []PaymentInput{
				{Method: PaymentNequi, AmountCents: 500_000}, // $5,000
				{Method: PaymentCash, AmountCents: 505_000},  // $5,030 -> $5,050
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    1_005_000,
				CashPaidCents:     505_000,
				NonCashPaidCents:  500_000,
				CashRoundingCents: 2_000,
			},
		},
		{
			name:       "mixed payment where digital covers odd remainder needs zero cash rounding",
			totalCents: 1_003_000, // $10,030
			payments: []PaymentInput{
				{Method: PaymentBankTransfer, AmountCents: 503_000}, // $5,030
				{Method: PaymentCash, AmountCents: 500_000},         // $5,000 exact
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    1_003_000,
				CashPaidCents:     500_000,
				NonCashPaidCents:  503_000,
				CashRoundingCents: 0,
			},
		},
		{
			name:       "store credit pays the exact total without rounding",
			totalCents: 1_003_000,
			payments:   []PaymentInput{{Method: PaymentStoreCredit, AmountCents: 1_003_000}},
			wantSummary: PaymentSummary{
				TotalPaidCents:   1_003_000,
				NonCashPaidCents: 1_003_000,
			},
		},
		{
			name:       "on account pays the exact total without rounding",
			totalCents: 1_003_000,
			payments:   []PaymentInput{{Method: PaymentOnAccount, AmountCents: 1_003_000}},
			wantSummary: PaymentSummary{
				TotalPaidCents:   1_003_000,
				NonCashPaidCents: 1_003_000,
			},
		},
		{
			name:       "store credit and on account leave only the cash part to round",
			totalCents: 1_003_000,
			payments: []PaymentInput{
				{Method: PaymentStoreCredit, AmountCents: 300_000},
				{Method: PaymentOnAccount, AmountCents: 200_000},
				{Method: PaymentCash, AmountCents: 505_000}, // $5,030 -> $5,050
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    1_005_000,
				CashPaidCents:     505_000,
				NonCashPaidCents:  500_000,
				CashRoundingCents: 2_000,
			},
		},
		{
			name:       "on account rounded like cash fails",
			totalCents: 1_003_000,
			payments:   []PaymentInput{{Method: PaymentOnAccount, AmountCents: 1_005_000}},
			wantErr:    ErrPaymentMismatch,
		},
		{
			name:       "zero total with no payments is valid",
			totalCents: 0,
			payments:   nil,
		},
		{
			name:       "digital payment trying to apply $50 rounding fails",
			totalCents: 1_003_000,
			payments: []PaymentInput{
				{Method: PaymentNequi, AmountCents: 1_005_000},
			},
			wantErr: ErrPaymentMismatch,
		},
		{
			name:       "underpaid cash fails",
			totalCents: 1_003_000,
			payments: []PaymentInput{
				{Method: PaymentCash, AmountCents: 1_000_000},
			},
			wantErr: ErrPaymentMismatch,
		},
		{
			name:       "non-cash already covers total with extra cash fails",
			totalCents: 1_000_000,
			payments: []PaymentInput{
				{Method: PaymentBreB, AmountCents: 1_000_000},
				{Method: PaymentCash, AmountCents: 5_000},
			},
			wantErr: ErrPaymentMismatch,
		},
		{
			name:       "cash payment sum overflow fails instead of wrapping",
			totalCents: 5_000,
			payments: []PaymentInput{
				{Method: PaymentCash, AmountCents: math.MaxInt64},
				{Method: PaymentCash, AmountCents: math.MaxInt64},
				{Method: PaymentCash, AmountCents: 5_002},
			},
			wantErr: ErrAmountOverflow,
		},
		{
			name:       "non-cash payment sum overflow fails instead of wrapping negative",
			totalCents: 5_000,
			payments: []PaymentInput{
				{Method: PaymentNequi, AmountCents: math.MaxInt64},
				{Method: PaymentNequi, AmountCents: math.MaxInt64},
				{Method: PaymentCash, AmountCents: 5_000},
			},
			wantErr: ErrAmountOverflow,
		},
		{
			name:       "MaxInt64 total with cash rounds down cleanly without overflow",
			totalCents: math.MaxInt64, // ends in 5807 -> rem 807 < 2500 -> rounding -807
			payments: []PaymentInput{
				{Method: PaymentCash, AmountCents: math.MaxInt64 - 807},
			},
			wantSummary: PaymentSummary{
				TotalPaidCents:    math.MaxInt64 - 807,
				CashPaidCents:     math.MaxInt64 - 807,
				NonCashPaidCents:  0,
				CashRoundingCents: -807,
			},
		},
		{
			name:       "empty payments for positive total fails",
			totalCents: 5_000,
			payments:   nil,
			wantErr:    ErrEmptyPayments,
		},
		{
			name:       "invalid payment method fails",
			totalCents: 5_000,
			payments:   []PaymentInput{{Method: "crypto", AmountCents: 5_000}},
			wantErr:    ErrInvalidPaymentMethod,
		},
		{
			name:       "non-positive payment amount fails",
			totalCents: 5_000,
			payments:   []PaymentInput{{Method: PaymentCash, AmountCents: 0}},
			wantErr:    ErrInvalidPaymentAmount,
		},
		{
			name:       "negative sale total fails",
			totalCents: -100,
			wantErr:    ErrInvalidAmount,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidatePayments(tt.totalCents, tt.payments)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ValidatePayments() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if got != tt.wantSummary {
				t.Fatalf("ValidatePayments() = %+v, want %+v", got, tt.wantSummary)
			}
			if got.TotalPaidCents != tt.totalCents+got.CashRoundingCents {
				t.Fatalf("reconciliation invariant broken: paid %d != total %d + rounding %d",
					got.TotalPaidCents, tt.totalCents, got.CashRoundingCents)
			}
		})
	}
}

func TestSplitDiscountAndChargedTaxes(t *testing.T) {
	shares, err := SplitDiscount(100, []int64{100, 100, 100})
	if err != nil {
		t.Fatalf("SplitDiscount() error = %v", err)
	}
	if len(shares) != 3 || shares[0] != 34 || shares[1] != 33 || shares[2] != 33 {
		t.Fatalf("SplitDiscount(100, [100,100,100]) = %v, want [34 33 33]", shares)
	}

	got, err := CalculateDiscountedSale(TaxRegimeResponsableIVA, []LineInput{
		{QtyMilli: 1_000, UnitPriceCents: 119_000, TaxType: TaxIVA19, TaxRateBps: 1900, PriceIncludesTax: true, DiscountCents: 19_000},
		{QtyMilli: 1_000, UnitPriceCents: 100_000, TaxType: TaxExento, TaxRateBps: 0, PriceIncludesTax: false},
		{QtyMilli: 1_000, UnitPriceCents: 100_000, TaxType: TaxExcluido, TaxRateBps: 0, PriceIncludesTax: false},
	}, 30_000)
	if err != nil {
		t.Fatalf("CalculateDiscountedSale() error = %v", err)
	}
	var sumSaleDisc int64
	for _, l := range got.Lines {
		sumSaleDisc += l.SaleDiscountCents
	}
	if sumSaleDisc != 30_000 {
		t.Fatalf("sum(SaleDiscountCents) = %d, want 30000", sumSaleDisc)
	}

	if taxes := ChargedTaxes(TaxRegimeResponsableIVA, got.Lines[0]); len(taxes) != 1 || taxes[0].Code != "iva" || taxes[0].RateBps != 1900 {
		t.Fatalf("IVA19 taxes = %+v", taxes)
	}
	if taxes := ChargedTaxes(TaxRegimeResponsableIVA, got.Lines[1]); len(taxes) != 1 || taxes[0].Code != "iva" || taxes[0].RateBps != 0 || taxes[0].AmountCents != 0 {
		t.Fatalf("exento taxes = %+v", taxes)
	}
	if taxes := ChargedTaxes(TaxRegimeResponsableIVA, got.Lines[2]); len(taxes) != 0 {
		t.Fatalf("excluido taxes = %+v, want none", taxes)
	}
	if taxes := ChargedTaxes(TaxRegimeNoResponsable, got.Lines[0]); len(taxes) != 0 {
		t.Fatalf("no_responsable IVA taxes = %+v, want none", taxes)
	}

	summary, err := ValidatePayments(50_000, []PaymentInput{
		{Method: PaymentStoreCredit, AmountCents: 20_000},
		{Method: PaymentOnAccount, AmountCents: 30_000},
	})
	if err != nil || summary.NonCashPaidCents != 50_000 || summary.CashRoundingCents != 0 {
		t.Fatalf("credit payments = (%+v, %v)", summary, err)
	}
}
