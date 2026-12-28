package catalogimport

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
)

const (
	qtyScale      int64 = 1000
	costScale     int64 = 1_000_000
	maxQtyMilli   int64 = 99_999_999_999_999
	maxCostMicros int64 = 999_999_999_999_999_999

	// Excel stores IEEE-754 doubles with up to 17 XML digits even though its
	// decimal precision is 15 significant digits.
	excelSigDigits = 15
	maxExcelExp    = 18
	minExcelExp    = -15
)

var (
	reEsCoMoney       = regexp.MustCompile(`^[+-]?(\d+|\d{1,3}(\.\d{3})+)(,\d{1,6})?$`)
	reAmbiguousDotQty = regexp.MustCompile(`^[+-]?\d{1,3}(\.\d{3})+$`)
	rePlainQty        = regexp.MustCompile(`^[+-]?\d+([.,]\d+)?$`)
	reScientificText  = regexp.MustCompile(`^[+-]?\d+([.,]\d+)?[eE][+-]?\d+$`)
	reMonthOnly       = regexp.MustCompile(`^(\d{1,2}[/-]\d{4}|\d{4}[/-]\d{1,2})$`)
	reIncTax          = regexp.MustCompile(`^(?:inc|impoconsumo)\s+([0-9]+(?:[.,][0-9]{1,2})?)\s*%?$`)
)

type numberMode int

const (
	modeMoney numberMode = iota
	modeQuantity
)

// normalizeExcelNumeric normalizes a raw numeric Excel XML value without using
// floating point. It rejects extreme exponents (preventing big.Rat CPU DoS on
// inputs like 1e999999) and rounds 17-digit IEEE-754 artifacts such as
// "0.19000000000000001" or "1234.5599999999999" half-up to 15 significant digits.
func normalizeExcelNumeric(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 64 {
		return "", false
	}

	sign := ""
	switch s[0] {
	case '-':
		sign = "-"
		s = s[1:]
	case '+':
		s = s[1:]
	}
	if s == "" {
		return "", false
	}

	mantissa := s
	exp := 0
	if idx := strings.IndexAny(s, "eE"); idx >= 0 {
		mantissa = s[:idx]
		expStr := s[idx+1:]
		if expStr == "" || len(expStr) > 5 {
			return "", false
		}
		v, err := strconv.Atoi(expStr)
		if err != nil || v < -20 || v > 20 {
			return "", false
		}
		exp = v
	}

	intPart, fracPart, hasDot := strings.Cut(mantissa, ".")
	if hasDot && strings.Contains(fracPart, ".") {
		return "", false
	}
	digitsStr := intPart + fracPart
	if digitsStr == "" {
		return "", false
	}
	for i := range len(digitsStr) {
		if digitsStr[i] < '0' || digitsStr[i] > '9' {
			return "", false
		}
	}

	baseExp := exp - len(fracPart)
	digitsStr = strings.TrimLeft(digitsStr, "0")
	if digitsStr == "" {
		return "0", true
	}

	trimmed := strings.TrimRight(digitsStr, "0")
	baseExp += len(digitsStr) - len(trimmed)
	digits := []byte(trimmed)

	// Bound magnitude so big.Rat never allocates huge integers.
	msdExp := baseExp + len(digits) - 1
	if msdExp > maxExcelExp || msdExp < minExcelExp {
		return "", false
	}

	if len(digits) > excelSigDigits {
		carry := digits[excelSigDigits] >= '5'
		baseExp += len(digits) - excelSigDigits
		digits = digits[:excelSigDigits]
		for i := len(digits) - 1; i >= 0 && carry; i-- {
			if digits[i] == '9' {
				digits[i] = '0'
			} else {
				digits[i]++
				carry = false
			}
		}
		if carry {
			digits = append([]byte{'1'}, digits...)
		}
		trimmed = strings.TrimRight(string(digits), "0")
		baseExp += len(digits) - len(trimmed)
		digits = []byte(trimmed)
	}

	if baseExp == 0 {
		return sign + string(digits), true
	}
	return sign + string(digits) + "e" + strconv.Itoa(baseExp), true
}

// parseRatCell parses a numeric or text cell into an exact *big.Rat without
// floating point. Returns an error code when invalid.
func parseRatCell(raw string, isNumericCell bool, mode numberMode) (*big.Rat, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, "empty"
	}

	if isNumericCell {
		normalized, ok := normalizeExcelNumeric(s)
		if !ok {
			return nil, "invalid_number"
		}
		s = normalized
	} else {
		if mode == modeMoney {
			s = strings.Join(strings.Fields(strings.ReplaceAll(s, "$", "")), "")
			if !reEsCoMoney.MatchString(s) {
				return nil, "invalid_number"
			}
			s = strings.ReplaceAll(s, ".", "")
		} else {
			s = strings.Join(strings.Fields(s), "")
			if reAmbiguousDotQty.MatchString(s) {
				return nil, "ambiguous_thousands_separator"
			}
			if !rePlainQty.MatchString(s) {
				return nil, "invalid_number"
			}
		}
		s = strings.ReplaceAll(s, ",", ".")
	}

	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, "invalid_number"
	}
	return r, ""
}

// parseSalePriceCents parses a COP sale price (in pesos) into exact integer
// cents, rejecting negative values, >2 decimals, and values above MaxSalePriceCents.
func parseSalePriceCents(raw string, isNumericCell bool) (int64, string) {
	r, errCode := parseRatCell(raw, isNumericCell, modeMoney)
	if errCode != "" {
		return 0, "invalid_price"
	}
	if r.Sign() < 0 {
		return 0, "negative_price"
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(100, 1))
	if !scaled.IsInt() {
		return 0, "too_many_decimals"
	}
	num := scaled.Num()
	if !num.IsInt64() || num.Int64() > MaxSalePriceCents {
		return 0, "price_out_of_range"
	}
	return num.Int64(), ""
}

// parsePositiveFactor parses a conversion factor (>0, up to 3 decimals) into
// both its exact *big.Rat and canonical backend decimal string (e.g. "24", "0.5").
func parsePositiveFactor(raw string, isNumericCell bool) (*big.Rat, string, string) {
	r, errCode := parseRatCell(raw, isNumericCell, modeQuantity)
	if errCode != "" {
		if errCode == "ambiguous_thousands_separator" {
			return nil, "", errCode
		}
		return nil, "", "invalid_factor"
	}
	if r.Sign() <= 0 {
		return nil, "", "non_positive_factor"
	}
	milli, errCode := ratToExactMilli(r)
	if errCode != "" {
		return nil, "", errCode
	}
	return r, formatMilliCanonical(milli), ""
}

// parseNonNegativeCostRat parses an initial cost (in pesos per presentation)
// into an exact *big.Rat (max 6 decimals).
func parseNonNegativeCostRat(raw string, isNumericCell bool) (*big.Rat, string) {
	r, errCode := parseRatCell(raw, isNumericCell, modeMoney)
	if errCode != "" {
		return nil, "invalid_cost"
	}
	if r.Sign() < 0 {
		return nil, "negative_cost"
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(costScale, 1))
	if !scaled.IsInt() {
		return nil, "too_many_decimals"
	}
	if !scaled.Num().IsInt64() || scaled.Num().Int64() > maxCostMicros {
		return nil, "cost_out_of_range"
	}
	return r, ""
}

// parseNonNegativeStockRat parses an initial stock quantity (in the row's
// presentation) into an exact *big.Rat.
func parseNonNegativeStockRat(raw string, isNumericCell bool) (*big.Rat, string) {
	r, errCode := parseRatCell(raw, isNumericCell, modeQuantity)
	if errCode != "" {
		if errCode == "ambiguous_thousands_separator" {
			return nil, errCode
		}
		return nil, "invalid_stock"
	}
	if r.Sign() < 0 {
		return nil, "negative_stock"
	}
	return r, ""
}

// ratToExactMilli converts r to thousandths without rounding. Fails with
// "too_many_decimals" if r has more than 3 fractional digits.
func ratToExactMilli(r *big.Rat) (int64, string) {
	scaled := new(big.Rat).Mul(r, big.NewRat(qtyScale, 1))
	if !scaled.IsInt() {
		return 0, "too_many_decimals"
	}
	num := scaled.Num()
	if !num.IsInt64() || num.Int64() < 0 || num.Int64() > maxQtyMilli {
		return 0, "quantity_out_of_range"
	}
	return num.Int64(), ""
}

// ratToCostMicrosHalfUp converts a non-negative *big.Rat (in pesos per base
// unit) to millionths (NUMERIC(18,6)) using half-up rounding.
func ratToCostMicrosHalfUp(r *big.Rat) (int64, string) {
	if r.Sign() < 0 {
		return 0, "negative_cost"
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(costScale, 1))
	q, rem := new(big.Int).QuoRem(scaled.Num(), scaled.Denom(), new(big.Int))
	twiceRem := new(big.Int).Lsh(rem, 1)
	if twiceRem.Cmp(scaled.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > maxCostMicros {
		return 0, "cost_out_of_range"
	}
	return q.Int64(), ""
}

func formatMilliCanonical(milli int64) string {
	whole := milli / qtyScale
	frac := milli % qtyScale
	if frac == 0 {
		return fmt.Sprintf("%d", whole)
	}
	fracStr := strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	return fmt.Sprintf("%d.%s", whole, fracStr)
}

// parseBaseUnit maps canonical codes and common Spanish aliases to the 6
// allowed base_unit values.
func parseBaseUnit(raw string) (string, bool) {
	switch normalizeHeaderKey(raw) {
	case "unit", "unidad", "unidades", "und", "und.", "u":
		return "unit", true
	case "kg", "kilogramo", "kilogramos", "kilo", "kilos":
		return "kg", true
	case "g", "gr", "gramo", "gramos":
		return "g", true
	case "l", "lt", "litro", "litros":
		return "l", true
	case "ml", "mililitro", "mililitros":
		return "ml", true
	case "m", "mt", "metro", "metros":
		return "m", true
	default:
		return "", false
	}
}

// parseTaxCell parses Colombian DIAN tax labels or numeric Excel percentage
// cells into (taxType, taxRate, errCode). A bare 0 is rejected as ambiguous.
func parseTaxCell(raw string, isNumericCell bool) (string, string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", "required"
	}

	if isNumericCell {
		normalized, ok := normalizeExcelNumeric(trimmed)
		if !ok {
			return "", "", "invalid_tax"
		}
		r, ok := new(big.Rat).SetString(normalized)
		if !ok {
			return "", "", "invalid_tax"
		}
		switch {
		case r.Sign() == 0:
			return "", "", "ambiguous_zero_tax"
		case r.Cmp(big.NewRat(5, 100)) == 0 || r.Cmp(big.NewRat(5, 1)) == 0:
			return string(pos.TaxIVA5), "5.00", ""
		case r.Cmp(big.NewRat(19, 100)) == 0 || r.Cmp(big.NewRat(19, 1)) == 0:
			return string(pos.TaxIVA19), "19.00", ""
		default:
			return "", "", "invalid_tax"
		}
	}

	label := normalizeHeaderKey(trimmed)
	switch label {
	case "excluido", "excluido (0%)", "excluido 0%":
		return string(pos.TaxExcluido), "0.00", ""
	case "exento", "exento (0%)", "exento 0%":
		return string(pos.TaxExento), "0.00", ""
	case "0", "0%", "0.0", "0,0", "0.00", "0,00", "0.00%", "0,00%":
		return "", "", "ambiguous_zero_tax"
	case "5%", "5", "5.00%", "5,00%", "iva 5%", "iva 5", "iva_5":
		return string(pos.TaxIVA5), "5.00", ""
	case "19%", "19", "19.00%", "19,00%", "iva 19%", "iva 19", "iva_19":
		return string(pos.TaxIVA19), "19.00", ""
	}

	if m := reIncTax.FindStringSubmatch(label); m != nil {
		rateStr := strings.ReplaceAll(m[1], ",", ".")
		r, ok := new(big.Rat).SetString(rateStr)
		if !ok || r.Sign() <= 0 || r.Cmp(big.NewRat(100, 1)) > 0 {
			return "", "", "invalid_tax"
		}
		bps := new(big.Rat).Mul(r, big.NewRat(100, 1))
		if !bps.IsInt() {
			return "", "", "invalid_tax"
		}
		bpsInt := bps.Num().Int64()
		if err := pos.ValidateTax(pos.TaxINC, bpsInt); err != nil {
			return "", "", "invalid_tax"
		}
		return string(pos.TaxINC), fmt.Sprintf("%d.%02d", bpsInt/100, bpsInt%100), ""
	}

	return "", "", "invalid_tax"
}

// numericCellDigits returns the digits of a code that Excel stored as a number.
// exact is false when Excel already lost some, and ok is false when it is not a
// whole number.
func numericCellDigits(raw string) (digits string, exact, ok bool) {
	if strings.ContainsAny(raw, "eE") {
		return "", false, false
	}
	r, valid := new(big.Rat).SetString(raw)
	if !valid || !r.IsInt() || r.Sign() < 0 {
		return "", true, false
	}
	digits = r.Num().String()
	return digits, len(digits) <= excelSigDigits, true
}

// parseLotCodeCell returns the normalized lot code of a non-blank cell.
func parseLotCodeCell(raw string, isNumericCell bool) (string, string) {
	if isNumericCell {
		digits, exact, ok := numericCellDigits(strings.TrimSpace(raw))
		switch {
		case !exact:
			return "", "lot_code_precision_lost"
		case !ok:
			return "", "invalid_lot_code"
		}
		raw = digits
	}
	code, err := inventory.NormalizeLotCode(raw)
	if err != nil {
		return "", "invalid_lot_code"
	}
	return code, ""
}

// parseExpiryCell parses a date written as YYYY-MM-DD or DD/MM/YYYY. Cells that
// Excel formats as a date were already turned into the former by parseXLSX, so
// a bare number is not a date.
func parseExpiryCell(raw string, isNumericCell bool) (time.Time, string) {
	if isNumericCell {
		return time.Time{}, "invalid_expiry"
	}
	raw = strings.TrimSpace(raw)
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		day, err = time.Parse("2/1/2006", raw)
	}
	if err != nil {
		if reMonthOnly.MatchString(raw) {
			return time.Time{}, "expiry_day_required"
		}
		return time.Time{}, "invalid_expiry"
	}
	if inventory.ValidateExpiresOn(day) != nil {
		return time.Time{}, "expiry_out_of_range"
	}
	return day, ""
}

func parseBoolCell(raw string) (value, ok bool) {
	switch normalizeHeaderKey(raw) {
	case "si", "yes", "true", "verdadero", "1":
		return true, true
	case "no", "false", "falso", "0":
		return false, true
	}
	return false, false
}

// parseBarcodeCell validates a barcode cell, rejecting scientific notation or
// >15-digit numeric Excel cells where Excel already lost trailing digits.
func parseBarcodeCell(raw string, isNumericCell bool) (*string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ""
	}

	if isNumericCell {
		digits, exact, ok := numericCellDigits(trimmed)
		switch {
		case !exact:
			return nil, "barcode_precision_lost"
		case !ok:
			return nil, "invalid_barcode"
		}
		trimmed = digits
	} else if reScientificText.MatchString(trimmed) {
		return nil, "barcode_precision_lost"
	}

	if len(trimmed) > catalog.MaxBarcodeLength {
		return nil, "barcode_too_long"
	}
	for i := range len(trimmed) {
		if trimmed[i] < 0x20 || trimmed[i] > 0x7E {
			return nil, "invalid_barcode"
		}
	}
	return &trimmed, ""
}
