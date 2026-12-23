package catalog

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

// parseDecimal parses an unsigned decimal string with at most maxIntDigits
// integer digits and at most scale fractional digits into both its scaled
// int64 value (e.g. thousandths for scale=3, basis points for scale=2) and an
// exact pgtype.Numeric. It never uses floating point.
func parseDecimal(raw string, maxIntDigits, scale int) (int64, pgtype.Numeric, error) {
	if raw == "" {
		return 0, pgtype.Numeric{}, errors.New("value is required")
	}

	intPart, fracPart, hasDot := strings.Cut(raw, ".")
	if hasDot && strings.Contains(fracPart, ".") {
		return 0, pgtype.Numeric{}, errors.New("invalid decimal format")
	}
	if intPart == "" || len(intPart) > maxIntDigits {
		return 0, pgtype.Numeric{}, fmt.Errorf("integer part must have 1 to %d digits", maxIntDigits)
	}
	if hasDot && (fracPart == "" || len(fracPart) > scale) {
		return 0, pgtype.Numeric{}, fmt.Errorf("fractional part must have 1 to %d digits", scale)
	}

	var scaled int64
	for i := range len(intPart) {
		c := intPart[i]
		if c < '0' || c > '9' {
			return 0, pgtype.Numeric{}, errors.New("must contain only ASCII digits")
		}
		scaled = scaled*10 + int64(c-'0')
	}

	for i := range scale {
		scaled *= 10
		if i < len(fracPart) {
			c := fracPart[i]
			if c < '0' || c > '9' {
				return 0, pgtype.Numeric{}, errors.New("must contain only ASCII digits")
			}
			scaled += int64(c - '0')
		}
	}

	num := pgtype.Numeric{
		Int:   big.NewInt(scaled),
		Exp:   int32(-scale), //nolint:gosec // scale is a small constant (2 or 3)
		Valid: true,
	}
	return scaled, num, nil
}

// formatNumeric formats a valid pgtype.Numeric as an exact fixed-scale decimal
// string (for example "10.000" for scale=3 or "19.00" for scale=2) without
// using floating point.
func formatNumeric(n pgtype.Numeric, scale int) (string, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int == nil {
		return "", errors.New("catalog: invalid numeric value")
	}

	absVal := new(big.Int).Abs(n.Int)
	shift := int(n.Exp) + scale
	ten := big.NewInt(10)

	switch {
	case shift > 0:
		factor := new(big.Int).Exp(ten, big.NewInt(int64(shift)), nil)
		absVal.Mul(absVal, factor)
	case shift < 0:
		factor := new(big.Int).Exp(ten, big.NewInt(int64(-shift)), nil)
		rem := new(big.Int)
		absVal.QuoRem(absVal, factor, rem)
		if rem.Sign() != 0 {
			return "", fmt.Errorf("catalog: numeric has more than %d fractional digits", scale)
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
	formatted := digits[:split] + "." + digits[split:]
	if n.Int.Sign() < 0 && absVal.Sign() > 0 {
		return "-" + formatted, nil
	}
	return formatted, nil
}
