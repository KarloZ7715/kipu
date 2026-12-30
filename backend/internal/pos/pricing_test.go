package pos

import (
	"errors"
	"math"
	"testing"
)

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
