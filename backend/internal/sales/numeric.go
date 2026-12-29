package sales

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/pos"
)

const (
	qtyScale     int64 = 1_000
	qtyExp       int32 = 3
	qtyIntDigits       = 11
	maxQtyMilli  int64 = 99_999_999_999_999
	// MaxMoneyCents matches JS Number.MAX_SAFE_INTEGER so frontend consumers
	// never lose precision on document totals.
	MaxMoneyCents int64 = 9_007_199_254_740_991
)

var (
	bigTen            = big.NewInt(10)
	bigQtyScale       = big.NewInt(qtyScale)
	bigCogsDenom      = big.NewInt(10_000_000) // (qtyMilli / 10^3) * (unitCostMicros / 10^6) * 100
	errInvalidNumeric = errors.New("sales: invalid numeric value")
)

func toNumeric(v int64, exp int32) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(v), Exp: -exp, Valid: true}
}

// parseQtyMilli parses a positive decimal string with up to 11 integer digits
// and 3 fractional digits into thousandths.
func parseQtyMilli(raw string) (int64, error) {
	if raw == "" {
		return 0, errors.New("must not be empty")
	}
	intPart, fracPart, hasDot := strings.Cut(raw, ".")
	if hasDot && strings.Contains(fracPart, ".") {
		return 0, errors.New("must be a valid decimal number")
	}
	if intPart == "" || len(intPart) > qtyIntDigits {
		return 0, fmt.Errorf("integer part must have 1 to %d digits", qtyIntDigits)
	}
	if hasDot && (fracPart == "" || len(fracPart) > int(qtyExp)) {
		return 0, fmt.Errorf("fractional part must have 1 to %d digits", qtyExp)
	}

	var scaled int64
	for i := range len(intPart) {
		c := intPart[i]
		if c < '0' || c > '9' {
			return 0, errors.New("must contain only ASCII digits")
		}
		scaled = scaled*10 + int64(c-'0')
	}
	for i := range int(qtyExp) {
		scaled *= 10
		if i < len(fracPart) {
			c := fracPart[i]
			if c < '0' || c > '9' {
				return 0, errors.New("must contain only ASCII digits")
			}
			scaled += int64(c - '0')
		}
	}
	if scaled <= 0 || scaled > maxQtyMilli {
		return 0, errors.New("must be greater than zero")
	}
	return scaled, nil
}

// parsePercentBps parses a percentage from 0 to 100 with up to 2 decimals into
// basis points.
func parsePercentBps(raw string) (int64, error) {
	invalid := errors.New("must be a percentage from 0 to 100 with at most 2 decimals")
	intPart, fracPart, hasDot := strings.Cut(raw, ".")
	if intPart == "" || len(intPart) > 3 || len(fracPart) > 2 || hasDot && fracPart == "" {
		return 0, invalid
	}
	var bps int64
	for _, c := range []byte(intPart + (fracPart + "00")[:2]) {
		if c < '0' || c > '9' {
			return 0, invalid
		}
		bps = bps*10 + int64(c-'0')
	}
	if bps > pos.RateScale {
		return 0, invalid
	}
	return bps, nil
}

func formatPercentBps(bps int64) string {
	return fmt.Sprintf("%d.%02d", bps/100, bps%100)
}

// fromNumeric returns n * 10^exp as an exact int64 without rounding.
func fromNumeric(n pgtype.Numeric, exp int32) (int64, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite {
		return 0, errInvalidNumeric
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
		return 0, errors.New("sales: numeric out of range")
	case shift > 0:
		v.Mul(v, new(big.Int).Exp(bigTen, big.NewInt(shift), nil))
	case shift < 0:
		rem := new(big.Int)
		v.QuoRem(v, new(big.Int).Exp(bigTen, big.NewInt(-shift), nil), rem)
		if rem.Sign() != 0 {
			return 0, fmt.Errorf("sales: numeric has more than %d decimals", exp)
		}
	}
	if !v.IsInt64() {
		return 0, errors.New("sales: numeric out of range")
	}
	return v.Int64(), nil
}

// formatNumeric formats a valid pgtype.Numeric with exactly scale decimal places.
func formatNumeric(n pgtype.Numeric, scale int) (string, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int == nil {
		return "", errInvalidNumeric
	}
	absVal := new(big.Int).Abs(n.Int)
	shift := int(n.Exp) + scale
	switch {
	case shift > 0:
		absVal.Mul(absVal, new(big.Int).Exp(bigTen, big.NewInt(int64(shift)), nil))
	case shift < 0:
		rem := new(big.Int)
		absVal.QuoRem(absVal, new(big.Int).Exp(bigTen, big.NewInt(int64(-shift)), nil), rem)
		if rem.Sign() != 0 {
			return "", fmt.Errorf("sales: numeric has more than %d decimals", scale)
		}
	}
	digits := absVal.String()
	if scale == 0 {
		if n.Int.Sign() < 0 && absVal.Sign() > 0 {
			return "-" + digits, nil
		}
		return digits, nil
	}
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale-len(digits)+1) + digits
	}
	split := len(digits) - scale
	out := digits[:split] + "." + digits[split:]
	if n.Int.Sign() < 0 && absVal.Sign() > 0 {
		return "-" + out, nil
	}
	return out, nil
}

// computeBaseQtyMilli computes exact base_quantity = quantity * conversion_factor
// with zero rounding, matching the sale_items_base_quantity_exact constraint.
func computeBaseQtyMilli(qtyMilli, factorMilli int64) (int64, error) {
	if qtyMilli <= 0 || factorMilli <= 0 {
		return 0, errors.New("quantity and conversion_factor must be positive")
	}
	prod := new(big.Int).Mul(big.NewInt(qtyMilli), big.NewInt(factorMilli))
	baseQtyBig, rem := new(big.Int).QuoRem(prod, bigQtyScale, new(big.Int))
	if rem.Sign() != 0 {
		return 0, errors.New("quantity multiplied by conversion_factor must have at most 3 decimals")
	}
	if !baseQtyBig.IsInt64() || baseQtyBig.Int64() <= 0 || baseQtyBig.Int64() > maxQtyMilli {
		return 0, errors.New("converted base_quantity out of range")
	}
	return baseQtyBig.Int64(), nil
}

// computeAllocCogsCents computes round(base_quantity * unit_cost * 100) using
// half-up rounding in big.Int, matching check_sale_item_complete in PostgreSQL.
func computeAllocCogsCents(qtyMilli, unitCostMicros int64) (int64, error) {
	if qtyMilli < 0 || unitCostMicros < 0 {
		return 0, errors.New("sales: negative allocation quantity or unit cost")
	}
	num := new(big.Int).Mul(big.NewInt(qtyMilli), big.NewInt(unitCostMicros))
	q, r := new(big.Int).QuoRem(num, bigCogsDenom, new(big.Int))
	if new(big.Int).Lsh(r, 1).Cmp(bigCogsDenom) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, errors.New("sales: allocation COGS exceeds int64 range")
	}
	return q.Int64(), nil
}
