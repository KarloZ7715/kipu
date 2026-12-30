package sales

import (
	"math/rand/v2"
	"testing"
)

func TestProrate(t *testing.T) {
	for _, tt := range []struct{ amount, part, whole, want int64 }{
		{100, 1, 3, 33},
		{100, 2, 3, 67},
		{1, 1, 2, 1},
		{-1, 1, 2, -1},
		{-100, 1, 3, -33},
		{100, 0, 3, 0},
		{100, 3, 3, 100},
		{5, 1, 0, 0},
		{MaxMoneyCents, maxQtyMilli, maxQtyMilli, MaxMoneyCents},
	} {
		if got := prorate(tt.amount, tt.part, tt.whole); got != tt.want {
			t.Errorf("prorate(%d, %d, %d) = %d, want %d", tt.amount, tt.part, tt.whole, got, tt.want)
		}
	}

	// Any number of parts, in any sizes, adds up to the whole and never goes
	// against its sign.
	rng := rand.New(rand.NewPCG(13, 13)) //nolint:gosec // G404: reproducible test data.
	for range 1_000 {
		amount, whole := rng.Int64N(1_000_000), 1+rng.Int64N(20_000)
		var sum, done int64
		for done < whole {
			next := done + 1 + rng.Int64N(whole-done)
			part := prorate(amount, next, whole) - prorate(amount, done, whole)
			if part < 0 {
				t.Fatalf("a part of %d is %d", amount, part)
			}
			sum, done = sum+part, next
		}
		if sum != amount {
			t.Fatalf("parts of %d over %d add up to %d", amount, whole, sum)
		}
	}
}
