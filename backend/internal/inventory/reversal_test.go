package inventory

import (
	"errors"
	"math/big"
	"slices"
	"testing"
)

func TestReversalTargetPlan(t *testing.T) {
	const unit, peso = QtyScale, CostScale
	tests := map[string]struct {
		target   reversalTarget
		wantAvg  []int64
		wantCode []ReversalBlockerCode
	}{
		"mistyped cost": {
			target:  reversalTarget{balance: &balance{qtyMilli: 20 * unit, avgMicros: 5_050 * peso}, lines: []reversalLine{{10 * unit, 10_000 * peso}}},
			wantAvg: []int64{100 * peso},
		},
		"each line takes its own cost": {
			target: reversalTarget{
				balance: &balance{qtyMilli: 20 * unit, avgMicros: 162_500_000},
				lines:   []reversalLine{{10 * unit, 100 * peso}, {5 * unit, 400 * peso}},
			},
			wantAvg: []int64{225 * peso, 50 * peso},
		},
		"only purchase restores the cost before it": {
			target:  reversalTarget{balance: &balance{qtyMilli: 3 * unit, avgMicros: 333_333}, lines: []reversalLine{{unit, peso}, {2 * unit, 0}}, avgBefore: 7},
			wantAvg: []int64{0, 7},
		},
		"negative dust becomes zero": {
			target:  reversalTarget{balance: &balance{qtyMilli: 3 * unit, avgMicros: 333_333}, lines: []reversalLine{{unit, peso}}},
			wantAvg: []int64{0},
		},
		"largest negative dust": {
			target:  reversalTarget{balance: &balance{qtyMilli: 2 * unit, avgMicros: peso}, lines: []reversalLine{{unit, 2*peso + 20}}},
			wantAvg: []int64{0},
		},
		"past the negative dust": {
			target:   reversalTarget{balance: &balance{qtyMilli: 2 * unit, avgMicros: peso}, lines: []reversalLine{{unit, 2*peso + 21}}},
			wantCode: []ReversalBlockerCode{BlockerNegativeValue},
		},
		"largest positive dust without stock": {
			target:  reversalTarget{balance: &balance{qtyMilli: unit, avgMicros: peso + 10}, lines: []reversalLine{{unit, peso}}, avgBefore: 5},
			wantAvg: []int64{5},
		},
		"past the positive dust without stock": {
			target:   reversalTarget{balance: &balance{qtyMilli: unit, avgMicros: peso + 11}, lines: []reversalLine{{unit, peso}}},
			wantCode: []ReversalBlockerCode{BlockerValueWithoutStock},
		},
		"negative value without stock": {
			target:   reversalTarget{balance: &balance{qtyMilli: unit, avgMicros: peso}, lines: []reversalLine{{unit, 2 * peso}}},
			wantCode: []ReversalBlockerCode{BlockerNegativeValue},
		},
		"all history blockers at once": {
			target: reversalTarget{
				balance: &balance{qtyMilli: unit, avgMicros: peso}, lines: []reversalLine{{2 * unit, peso}},
				depletedSince: true, costCorrectedSince: true, expired: true,
			},
			wantCode: []ReversalBlockerCode{
				BlockerBatchExpired, BlockerStockDepletedSince, BlockerCostCorrectedSince, BlockerInsufficientQuantity,
			},
		},
		"received onto negative stock": {
			target:   reversalTarget{balance: &balance{qtyMilli: 15 * unit, avgMicros: 700 * peso}, lines: []reversalLine{{10 * unit, 100 * peso}}, qtyBefore: -5 * unit},
			wantCode: []ReversalBlockerCode{BlockerStockDepletedSince},
		},
		"values far beyond int64": {
			target:  reversalTarget{balance: &balance{qtyMilli: maxQtyMilli, avgMicros: maxCostMicros}, lines: []reversalLine{{maxQtyMilli - unit, maxCostMicros}}},
			wantAvg: []int64{maxCostMicros},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			avg, codes, err := tt.target.plan()
			if err != nil || !slices.Equal(avg, tt.wantAvg) || !slices.Equal(codes, tt.wantCode) {
				t.Fatalf("plan() = %v, %v, %v; want %v, %v", avg, codes, err, tt.wantAvg, tt.wantCode)
			}
		})
	}

	tooHigh := reversalTarget{balance: &balance{qtyMilli: 2 * unit, avgMicros: maxCostMicros}, lines: []reversalLine{{unit, 0}}}
	if _, _, err := tooHigh.plan(); !errors.Is(err, ErrInvalidMovement) {
		t.Fatalf("average out of range: error = %v, want ErrInvalidMovement", err)
	}
}

func TestEveryReversalBlockerHasARemedy(t *testing.T) {
	for _, code := range []ReversalBlockerCode{
		BlockerInsufficientQuantity, BlockerNegativeValue, BlockerValueWithoutStock,
		BlockerStockDepletedSince, BlockerCostCorrectedSince, BlockerBatchExpired,
	} {
		if info := reversalBlockers[code]; info.remedy == "" || info.message == "" {
			t.Errorf("%s has no remedy or message", code)
		}
	}
}

func TestDivHalfUpRoundsTiesAwayFromZero(t *testing.T) {
	for _, tt := range []struct{ num, den, want int64 }{
		{14, 10, 1}, {15, 10, 2}, {-14, 10, -1}, {-15, 10, -2}, {0, 10, 0}, {-20, 10, -2},
	} {
		if got := divHalfUp(big.NewInt(tt.num), big.NewInt(tt.den)).Int64(); got != tt.want {
			t.Errorf("divHalfUp(%d, %d) = %d, want %d", tt.num, tt.den, got, tt.want)
		}
	}
}
