package pos

import (
	"errors"
	"math"
	"testing"
)

func excluded(qtyMilli, unitPriceCents, discountCents int64) LineInput {
	return LineInput{QtyMilli: qtyMilli, UnitPriceCents: unitPriceCents, TaxType: TaxExcluido, DiscountCents: discountCents}
}

func TestSalePercentCents(t *testing.T) {
	for name, tt := range map[string]struct {
		lines []LineInput
		bps   int64
		want  int64
	}{
		"after the discounts of the lines": {[]LineInput{excluded(1000, 100_000, 20_000), excluded(2000, 10_000, 0)}, 1_000, 10_000},
		"half a cent rounds up":            {[]LineInput{excluded(1000, 5, 0)}, 1_000, 1},
		"under half a cent rounds down":    {[]LineInput{excluded(1000, 4, 0)}, 1_000, 0},
		"decimals":                         {[]LineInput{excluded(1000, 100_000, 0)}, 1_250, 12_500},
		"everything":                       {[]LineInput{excluded(1000, 333, 0)}, RateScale, 333},
		"large amounts":                    {[]LineInput{excluded(1000, math.MaxInt64, 0)}, RateScale, math.MaxInt64},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := SalePercentCents(tt.lines, tt.bps)
			if err != nil || got != tt.want {
				t.Errorf("SalePercentCents() = %d, %v; want %d", got, err, tt.want)
			}
		})
	}

	if _, err := SalePercentCents([]LineInput{excluded(1000, math.MaxInt64, 0), excluded(1000, 1, 0)}, 1); !errors.Is(err, ErrAmountOverflow) {
		t.Errorf("overflow error = %v, want ErrAmountOverflow", err)
	}
	if _, err := SalePercentCents([]LineInput{excluded(1000, 1, 2)}, 1); !errors.Is(err, ErrDiscountTooLarge) {
		t.Errorf("large line discount error = %v, want ErrDiscountTooLarge", err)
	}
}

func TestWithinDiscountLimit(t *testing.T) {
	for name, tt := range map[string]struct {
		lines     []LineInput
		saleCents int64
		limitBps  int64
		want      bool
	}{
		"no discount without a limit": {[]LineInput{excluded(1000, 100_000, 0)}, 0, 0, true},
		"one cent without a limit":    {[]LineInput{excluded(1000, 100_000, 1)}, 0, 0, false},
		"line at the limit":           {[]LineInput{excluded(1000, 100_000, 10_000)}, 0, 1_000, true},
		"line one cent over":          {[]LineInput{excluded(1000, 100_000, 10_001)}, 0, 1_000, false},
		// 10% of 5 cents is half a cent, which a percentage rounds up to one.
		"line percentage rounded up":     {[]LineInput{excluded(1000, 5, 1)}, 0, 1_000, true},
		"line over that rounding":        {[]LineInput{excluded(1000, 5, 2)}, 0, 1_000, false},
		"free line of one cent":          {[]LineInput{excluded(1000, 1, 1)}, 0, 1_000, false},
		"free cent in a discounted sale": {[]LineInput{excluded(1000, 1, 1), excluded(1000, 100_000, 0)}, 10_000, 1_000, false},
		// The share may go under one and a half cents over the half allowed here.
		"share under the tolerance": {[]LineInput{excluded(1000, 5, 0)}, 1, 1_000, true},
		"share at the tolerance":    {[]LineInput{excluded(1000, 5, 0)}, 2, 1_000, false},
		// 5% of this sale is 85,975.5. It rounds up, and so does the share of the
		// third line: 67,501 for a line of 1,350,000.
		"sale at the limit, rounded twice": {[]LineInput{excluded(33, 1_645_000, 0), excluded(1401, 225_000, 0), excluded(3000, 450_000, 0)}, 85_976, 500, true},
		"sale at the limit":                {[]LineInput{excluded(1000, 100_000, 0), excluded(1000, 50_000, 0)}, 15_000, 1_000, true},
		"sale over the limit":              {[]LineInput{excluded(1000, 100_000, 0), excluded(1000, 50_000, 0)}, 15_010, 1_000, false},
		"both together over the limit":     {[]LineInput{excluded(1000, 100_000, 10_000)}, 100, 1_000, false},
		"free product in a large sale":     {[]LineInput{excluded(1000, 100_000_000, 0), excluded(1000, 1_000, 1_000)}, 0, 1_000, false},
		"shares rounded up":                {[]LineInput{excluded(1000, 5, 0), excluded(1000, 5, 0), excluded(1000, 5, 0)}, 2, 1_000, true},
		"quantity counts":                  {[]LineInput{excluded(3000, 100_000, 30_000)}, 0, 1_000, true},
		"free line with a full limit":      {[]LineInput{excluded(1000, 100_000, 100_000)}, 0, RateScale, true},
		"amounts that overflow int64":      {[]LineInput{excluded(1000, math.MaxInt64, math.MaxInt64/2)}, 0, 1_000, false},
		"product that costs nothing":       {[]LineInput{excluded(1000, 0, 0)}, 0, 0, true},
		"list price counts, not discount":  {[]LineInput{excluded(1000, 100_000, 5_000)}, 5_000, 1_000, true},
	} {
		t.Run(name, func(t *testing.T) {
			totals, err := CalculateDiscountedSale(TaxRegimeNoResponsable, tt.lines, tt.saleCents)
			if err != nil {
				t.Fatal(err)
			}
			if got := WithinDiscountLimit(tt.lines, totals, tt.limitBps); got != tt.want {
				t.Errorf("WithinDiscountLimit() = %t, want %t", got, tt.want)
			}
		})
	}
}
