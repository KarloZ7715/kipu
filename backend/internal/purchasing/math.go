// Package purchasing implements tenant-scoped supplier management and atomic
// purchase reception integrated with the immutable inventory kardex.
package purchasing

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
)

const (
	qtyScale      int64 = 1000
	qtyExp        int32 = 3
	costExp       int32 = 6
	qtyIntDigits        = 11
	maxQtyMilli   int64 = 99_999_999_999_999
	maxCostMicros int64 = 999_999_999_999_999_999
	// MaxMoneyCents matches JS Number.MAX_SAFE_INTEGER so frontend BigInt/number
	// consumers never lose precision on document totals.
	MaxMoneyCents int64 = inventory.MaxMoneyCents
)

var (
	bigTen          = big.NewInt(10)
	bigQtyScale     = big.NewInt(qtyScale)
	bigCentsToMicro = big.NewInt(10_000_000) // (cents / 100) / (base qty / 1000) * 10^6
)

// lineTax is the tax a supplier charged on one line.
type lineTax struct {
	rateBps         int64
	costIncludesTax bool
	// deductible keeps the tax out of the inventory cost.
	deductible bool
}

type lineAmounts struct {
	qtyNumeric         pgtype.Numeric
	baseQtyMilli       int64
	baseQtyNumeric     pgtype.Numeric
	baseUnitCostMicros int64
	baseUnitCostNum    pgtype.Numeric
	taxBaseCents       int64
	taxAmountCents     int64
	lineTotalCents     int64
}

func toNumeric(v int64, exp int32) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(v), Exp: -exp, Valid: true}
}

// parseQtyMilli parses an unsigned decimal string with at most 11 integer
// digits and 3 fractional digits into thousandths and pgtype.Numeric.
func parseQtyMilli(raw string) (int64, pgtype.Numeric, error) {
	if raw == "" {
		return 0, pgtype.Numeric{}, errors.New("value is required")
	}
	intPart, fracPart, hasDot := strings.Cut(raw, ".")
	if hasDot && strings.Contains(fracPart, ".") {
		return 0, pgtype.Numeric{}, errors.New("invalid decimal format")
	}
	if intPart == "" || len(intPart) > qtyIntDigits {
		return 0, pgtype.Numeric{}, fmt.Errorf("integer part must have 1 to %d digits", qtyIntDigits)
	}
	if hasDot && (fracPart == "" || len(fracPart) > int(qtyExp)) {
		return 0, pgtype.Numeric{}, fmt.Errorf("fractional part must have 1 to %d digits", qtyExp)
	}

	var scaled int64
	for i := range len(intPart) {
		c := intPart[i]
		if c < '0' || c > '9' {
			return 0, pgtype.Numeric{}, errors.New("must contain only ASCII digits")
		}
		scaled = scaled*10 + int64(c-'0')
	}
	for i := range int(qtyExp) {
		scaled *= 10
		if i < len(fracPart) {
			c := fracPart[i]
			if c < '0' || c > '9' {
				return 0, pgtype.Numeric{}, errors.New("must contain only ASCII digits")
			}
			scaled += int64(c - '0')
		}
	}
	return scaled, toNumeric(scaled, qtyExp), nil
}

// numericToMilli converts a finite pgtype.Numeric to exact thousandths.
func numericToMilli(n pgtype.Numeric) (int64, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite {
		return 0, errors.New("purchasing: invalid numeric value")
	}
	v := new(big.Int)
	if n.Int != nil {
		v.Set(n.Int)
	}
	if v.Sign() == 0 {
		return 0, nil
	}

	shift := int64(n.Exp) + int64(qtyExp)
	switch {
	case shift > 19:
		return 0, errors.New("purchasing: numeric out of range")
	case shift > 0:
		v.Mul(v, new(big.Int).Exp(bigTen, big.NewInt(shift), nil))
	case shift < 0:
		rem := new(big.Int)
		v.QuoRem(v, new(big.Int).Exp(bigTen, big.NewInt(-shift), nil), rem)
		if rem.Sign() != 0 {
			return 0, errors.New("purchasing: numeric has more than 3 decimals")
		}
	}
	if !v.IsInt64() {
		return 0, errors.New("purchasing: numeric out of range")
	}
	return v.Int64(), nil
}

// formatNumeric formats a valid pgtype.Numeric as a fixed-scale decimal string.
func formatNumeric(n pgtype.Numeric, scale int) (string, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int == nil {
		return "", errors.New("purchasing: invalid numeric value")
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
			return "", fmt.Errorf("purchasing: numeric has more than %d decimals", scale)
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

// computeLineAmounts computes exact base_quantity (no rounding), the tax
// breakdown in cents, and base_unit_cost in millionths of a peso, rounding
// half-up with big.Int. The unit cost excludes the tax only when it is
// deductible.
func computeLineAmounts(qtyMilli, factorMilli, unitCostCents int64, tax lineTax) (lineAmounts, error) {
	if qtyMilli <= 0 {
		return lineAmounts{}, errors.New("quantity must be greater than zero")
	}
	if factorMilli <= 0 {
		return lineAmounts{}, errors.New("conversion_factor must be greater than zero")
	}
	if unitCostCents < 0 || unitCostCents > MaxMoneyCents {
		return lineAmounts{}, errors.New("unit_cost_cents out of range")
	}

	// base_quantity (thousandths) = (qtyMilli * factorMilli) / 1000, exact remainder == 0.
	prod := new(big.Int).Mul(big.NewInt(qtyMilli), big.NewInt(factorMilli))
	baseQtyBig, rem := new(big.Int).QuoRem(prod, bigQtyScale, new(big.Int))
	if rem.Sign() != 0 {
		return lineAmounts{}, errors.New("quantity multiplied by conversion_factor must have at most 3 decimals")
	}
	if !baseQtyBig.IsInt64() || baseQtyBig.Int64() <= 0 || baseQtyBig.Int64() > maxQtyMilli {
		return lineAmounts{}, errors.New("converted base_quantity out of range")
	}
	baseQtyMilli := baseQtyBig.Int64()

	baseCents, taxCents, totalCents, err := splitTax(qtyMilli, unitCostCents, tax)
	if err != nil {
		return lineAmounts{}, errors.New("line_total_cents out of range")
	}

	costCents := totalCents
	if tax.deductible {
		costCents = baseCents
	}
	costNum := new(big.Int).Mul(big.NewInt(costCents), bigCentsToMicro)
	baseUnitCostMicros, err := roundHalfUpDiv(costNum, baseQtyBig, maxCostMicros)
	if err != nil {
		return lineAmounts{}, errors.New("converted base_unit_cost out of range")
	}

	return lineAmounts{
		qtyNumeric:         toNumeric(qtyMilli, qtyExp),
		baseQtyMilli:       baseQtyMilli,
		baseQtyNumeric:     toNumeric(baseQtyMilli, qtyExp),
		baseUnitCostMicros: baseUnitCostMicros,
		baseUnitCostNum:    toNumeric(baseUnitCostMicros, costExp),
		taxBaseCents:       baseCents,
		taxAmountCents:     taxCents,
		lineTotalCents:     totalCents,
	}, nil
}

// splitTax prices quantity x unit cost and separates its tax, like a sale line
// in pos.CalculateSale.
func splitTax(qtyMilli, unitCostCents int64, tax lineTax) (base, amount, total int64, err error) {
	gross, err := mulDivHalfUp(qtyMilli, unitCostCents, qtyScale)
	if err != nil {
		return 0, 0, 0, err
	}
	switch {
	case tax.rateBps == 0:
		return gross, 0, gross, nil
	case tax.costIncludesTax:
		base, err = mulDivHalfUp(gross, pos.RateScale, pos.RateScale+tax.rateBps)
		return base, gross - base, gross, err
	}
	amount, err = mulDivHalfUp(gross, tax.rateBps, pos.RateScale)
	if err != nil || gross > MaxMoneyCents-amount {
		return 0, 0, 0, errors.New("value out of range")
	}
	return gross, amount, gross + amount, nil
}

// mulDivHalfUp returns a*b/den for non-negative values, up to MaxMoneyCents.
func mulDivHalfUp(a, b, den int64) (int64, error) {
	return roundHalfUpDiv(new(big.Int).Mul(big.NewInt(a), big.NewInt(b)), big.NewInt(den), MaxMoneyCents)
}

func roundHalfUpDiv(num, den *big.Int, maxVal int64) (int64, error) {
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Lsh(r, 1).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > maxVal {
		return 0, errors.New("value out of range")
	}
	return q.Int64(), nil
}
