package purchasing

import (
	"testing"
	"time"
)

func TestComputeLineAmounts(t *testing.T) {
	tests := []struct {
		name         string
		qtyMilli     int64
		factorMilli  int64
		unitCost     int64
		wantBaseQty  int64
		wantBaseCost int64
		wantTotal    int64
		wantErr      bool
	}{
		{
			name:         "unit presentation cents to pesos conversion",
			qtyMilli:     10_000,
			factorMilli:  1_000,
			unitCost:     125_050, // $1,250.50
			wantBaseQty:  10_000,
			wantBaseCost: 1_250_500_000, // 1250.500000 pesos
			wantTotal:    1_250_500,
		},
		{
			name:         "box of 100 exact division",
			qtyMilli:     3_000,
			factorMilli:  100_000,
			unitCost:     1_234_500, // $12,345.00
			wantBaseQty:  300_000,
			wantBaseCost: 123_450_000, // $123.45 per unit
			wantTotal:    3_703_500,
		},
		{
			name:         "box of 6 repeating decimal rounds half-up",
			qtyMilli:     2_000,
			factorMilli:  6_000,
			unitCost:     100_000, // $1,000.00
			wantBaseQty:  12_000,
			wantBaseCost: 166_666_667, // 166.666667 pesos
			wantTotal:    200_000,
		},
		{
			name:         "fractional quantity half-up line total",
			qtyMilli:     500,   // 0.5
			factorMilli:  2_000, // 2 -> base_qty = 1.000
			unitCost:     101,   // $1.01 -> 0.5 * 101 = 50.5 -> 51 cents
			wantBaseQty:  1_000,
			wantBaseCost: 510_000, // the 51 cents paid, not 50.5
			wantTotal:    51,
		},
		{
			name:         "free bonus goods cost zero",
			qtyMilli:     5_000,
			factorMilli:  1_000,
			unitCost:     0,
			wantBaseQty:  5_000,
			wantBaseCost: 0,
			wantTotal:    0,
		},
		{
			name:        "inexact base quantity rejected without rounding",
			qtyMilli:    500, // 0.5
			factorMilli: 125, // 0.125 -> 0.0625 (4 decimals)
			unitCost:    10_000,
			wantErr:     true,
		},
		{
			name:        "zero quantity rejected",
			qtyMilli:    0,
			factorMilli: 1_000,
			unitCost:    10_000,
			wantErr:     true,
		},
		{
			name:        "negative cost rejected",
			qtyMilli:    1_000,
			factorMilli: 1_000,
			unitCost:    -1,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := computeLineAmounts(tt.qtyMilli, tt.factorMilli, tt.unitCost, lineTax{})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.baseQtyMilli != tt.wantBaseQty || got.baseUnitCostMicros != tt.wantBaseCost || got.lineTotalCents != tt.wantTotal {
				t.Fatalf("got (baseQty=%d, baseCost=%d, total=%d), want (%d, %d, %d)",
					got.baseQtyMilli, got.baseUnitCostMicros, got.lineTotalCents,
					tt.wantBaseQty, tt.wantBaseCost, tt.wantTotal)
			}
		})
	}
}

func TestNormalizeNITAndPurchasedOn(t *testing.T) {
	raw := "  900.555.111-1  "
	got, err := normalizeNIT(&raw)
	if err != nil || got == nil || *got != "900555111-1" {
		t.Fatalf("normalizeNIT = (%v, %v), want 900555111-1", got, err)
	}

	// 2026-12-26 02:00 UTC is still 2026-12-25 21:00 COT.
	nowUTC := time.Date(2026, 12, 26, 2, 0, 0, 0, time.UTC)
	if _, err := parsePurchasedOn("2026-12-25", nowUTC); err != nil {
		t.Fatalf("today in COT rejected: %v", err)
	}
	if _, err := parsePurchasedOn("2026-12-26", nowUTC); err == nil {
		t.Fatal("tomorrow in COT accepted, want error")
	}
}

func TestComputeLineAmountsTax(t *testing.T) {
	tests := []struct {
		name                  string
		tax                   lineTax
		cost, base, amount    int64
		total, wantUnitMicros int64
	}{
		{"deductible", lineTax{rateBps: 1900, deductible: true}, 1_000_000, 1_000_000, 190_000, 1_190_000, 10_000_000_000},
		{"not deductible", lineTax{rateBps: 1900}, 1_000_000, 1_000_000, 190_000, 1_190_000, 11_900_000_000},
		{"included", lineTax{rateBps: 1900, costIncludesTax: true, deductible: true}, 1_000_000, 840_336, 159_664, 1_000_000, 8_403_360_000},
		{"included, not deductible", lineTax{rateBps: 500, costIncludesTax: true}, 1_000_000, 952_381, 47_619, 1_000_000, 10_000_000_000},
		{"half up", lineTax{rateBps: 500}, 10, 10, 1, 11, 110_000},
		{"untaxed", lineTax{costIncludesTax: true}, 999, 999, 0, 999, 9_990_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := computeLineAmounts(1_000, 1_000, tt.cost, tt.tax)
			if err != nil {
				t.Fatal(err)
			}
			if got.taxBaseCents != tt.base || got.taxAmountCents != tt.amount || got.lineTotalCents != tt.total || got.baseUnitCostMicros != tt.wantUnitMicros {
				t.Fatalf("got (%d, %d, %d, %d), want (%d, %d, %d, %d)",
					got.taxBaseCents, got.taxAmountCents, got.lineTotalCents, got.baseUnitCostMicros,
					tt.base, tt.amount, tt.total, tt.wantUnitMicros)
			}
		})
	}

	if _, err := computeLineAmounts(1_000, 1_000, MaxMoneyCents, lineTax{rateBps: 1900}); err == nil {
		t.Fatal("total beyond MaxMoneyCents accepted")
	}
}
