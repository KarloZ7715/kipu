package inventory

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errNotFinite  = errors.New("numeric is NULL, NaN, or infinite")
	errPrecision  = errors.New("numeric has more decimals than expected")
	errOutOfRange = errors.New("numeric does not fit int64")
	bigTen        = big.NewInt(10)
)

// toNumeric returns v / 10^exp as a NUMERIC, without any float conversion.
func toNumeric(v int64, exp int32) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(v), Exp: -exp, Valid: true}
}

// fromNumeric returns n * 10^exp as an int64. It fails instead of rounding
// when n has more than exp decimals.
func fromNumeric(n pgtype.Numeric, exp int32) (int64, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite {
		return 0, errNotFinite
	}

	v := new(big.Int)
	if n.Int != nil {
		v.Set(n.Int)
	}
	if v.Sign() == 0 {
		return 0, nil
	}

	shift := int64(n.Exp) + int64(exp)
	switch {
	case shift > 19:
		return 0, errOutOfRange
	case shift > 0:
		v.Mul(v, new(big.Int).Exp(bigTen, big.NewInt(shift), nil))
	case shift < 0:
		var rem big.Int
		v.QuoRem(v, new(big.Int).Exp(bigTen, big.NewInt(-shift), nil), &rem)
		if rem.Sign() != 0 {
			return 0, errPrecision
		}
	}

	if !v.IsInt64() {
		return 0, errOutOfRange
	}
	return v.Int64(), nil
}

// roundHalfUpDiv divides num by den (both non-negative, den > 0) with half-up
// rounding and verifies the result fits maxCostMicros.
func roundHalfUpDiv(num, den *big.Int) (int64, error) {
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	twiceR := new(big.Int).Lsh(r, 1)
	if twiceR.Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > maxCostMicros {
		return 0, fmt.Errorf("%w: average cost out of range", ErrInvalidMovement)
	}
	return q.Int64(), nil
}

// movingAverageCost computes the moving weighted average cost (in millionths
// of a currency unit) after receiving inQtyMilli (> 0) at inCostMicros (>= 0).
// When prior stock is zero or negative, the incoming unit cost is adopted.
func movingAverageCost(qtyMilli, avgMicros, inQtyMilli, inCostMicros int64) (int64, error) {
	if qtyMilli <= 0 {
		return inCostMicros, nil
	}
	value := new(big.Int).Mul(big.NewInt(qtyMilli), big.NewInt(avgMicros))
	value.Add(value, new(big.Int).Mul(big.NewInt(inQtyMilli), big.NewInt(inCostMicros)))
	return roundHalfUpDiv(value, big.NewInt(qtyMilli+inQtyMilli))
}
