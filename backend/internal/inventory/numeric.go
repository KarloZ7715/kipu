package inventory

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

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

// divHalfUp divides num by den (> 0). Ties round away from zero, as PostgreSQL
// rounds NUMERIC.
func divHalfUp(num, den *big.Int) *big.Int {
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if r.Lsh(r, 1).CmpAbs(den) >= 0 {
		q.Add(q, big.NewInt(int64(num.Sign())))
	}
	return q
}

// stockValue returns qtyMilli at costMicros in billionths of a currency unit.
func stockValue(qtyMilli, costMicros int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(qtyMilli), big.NewInt(costMicros))
}

// roundHalfUpDiv divides num by den (both non-negative, den > 0) with half-up
// rounding and verifies the result fits maxCostMicros.
func roundHalfUpDiv(num, den *big.Int) (int64, error) {
	q := divHalfUp(num, den)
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
	value := stockValue(qtyMilli, avgMicros)
	value.Add(value, stockValue(inQtyMilli, inCostMicros))
	return roundHalfUpDiv(value, big.NewInt(qtyMilli+inQtyMilli))
}

// parseDecimal returns raw, an unsigned decimal with at most intDigits integer
// digits and exp decimals, scaled by 10^exp. intDigits+exp must not exceed 18.
func parseDecimal(raw string, intDigits, exp int) (int64, bool) {
	whole, frac, hasDot := strings.Cut(raw, ".")
	if len(whole) < 1 || len(whole) > intDigits || len(frac) > exp || (hasDot && frac == "") {
		return 0, false
	}
	digits := whole + frac + strings.Repeat("0", exp-len(frac))
	if strings.Trim(digits, "0123456789") != "" {
		return 0, false
	}
	v, err := strconv.ParseInt(digits, 10, 64)
	return v, err == nil
}

// ParseQuantity returns a positive quantity, such as "12.5", in thousandths. It
// returns a *ValidationError for more than 11 integer digits or 3 decimals.
func ParseQuantity(raw string) (int64, error) {
	milli, ok := parseDecimal(raw, qtyIntDigits, qtyExp)
	if !ok {
		return 0, &ValidationError{Field: "quantity", Message: "must be a number with up to 11 digits and 3 decimals"}
	}
	if milli == 0 {
		return 0, &ValidationError{Field: "quantity", Message: "must be greater than zero"}
	}
	return milli, nil
}

// ParseCountedQuantity is ParseQuantity for a physical count, which can find
// nothing.
func ParseCountedQuantity(raw string) (int64, error) {
	milli, ok := parseDecimal(raw, qtyIntDigits, qtyExp)
	if !ok {
		return 0, &ValidationError{Field: "counted_quantity", Message: "must be a number with up to 11 digits and 3 decimals"}
	}
	return milli, nil
}

// ParseCost returns a unit cost of zero or more, such as "12.5", in millionths.
// It returns a *ValidationError on field for more than 12 integer digits or 6
// decimals.
func ParseCost(field, raw string) (int64, error) {
	micros, ok := parseDecimal(raw, costIntDigits, costExp)
	if !ok {
		return 0, &ValidationError{Field: field, Message: "must be a number with up to 12 digits and 6 decimals"}
	}
	return micros, nil
}

// FormatCost formats millionths with exactly 6 decimals.
func FormatCost(micros int64) string { return formatScaledInt(micros, costExp) }

// FormatQuantity formats thousandths with exactly 3 decimals.
func FormatQuantity(milli int64) string { return formatScaledInt(milli, qtyExp) }
