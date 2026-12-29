// Package pos holds pure point-of-sale calculation and validation logic for
// Colombian taxes, cash rounding, and mixed payments.
package pos

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
)

const (
	// QtyScale represents 1.000 units in thousandths (matches NUMERIC(14,3)).
	QtyScale int64 = 1_000
	// RateScale represents 100.00% in basis points (matches NUMERIC(5,2)).
	RateScale int64 = 10_000
	// CashRoundingStepCents is $50 COP in minor units (cents).
	CashRoundingStepCents int64 = 5_000
)

var (
	ErrInvalidTaxRegime     = errors.New("pos: invalid tax regime")
	ErrInvalidTaxType       = errors.New("pos: invalid tax type")
	ErrInvalidTaxRate       = errors.New("pos: invalid tax rate for tax type")
	ErrInvalidQuantity      = errors.New("pos: quantity must be greater than zero")
	ErrInvalidAmount        = errors.New("pos: amount must be non-negative")
	ErrAmountOverflow       = errors.New("pos: amount exceeds int64 range")
	ErrEmptySale            = errors.New("pos: sale must have at least one line")
	ErrEmptyPayments        = errors.New("pos: sale with positive total requires at least one payment")
	ErrInvalidPaymentMethod = errors.New("pos: invalid payment method")
	ErrInvalidPaymentAmount = errors.New("pos: payment amount must be greater than zero")
	ErrPaymentMismatch      = errors.New("pos: payments do not match total plus cash rounding")
	ErrDiscountTooLarge     = errors.New("pos: discount exceeds the amount it applies to")
)

// TaxRegime identifies whether a tenant collects and breaks down IVA.
type TaxRegime string

const (
	TaxRegimeResponsableIVA TaxRegime = "responsable_iva" //nolint:misspell // Colombian DIAN enum value
	TaxRegimeNoResponsable  TaxRegime = "no_responsable"  //nolint:misspell // Colombian DIAN enum value
)

// TaxType classifies a sale line's Colombian tax treatment.
type TaxType string

const (
	TaxExcluido TaxType = "excluido"
	TaxExento   TaxType = "exento"
	TaxIVA5     TaxType = "iva_5"
	TaxIVA19    TaxType = "iva_19"
	TaxINC      TaxType = "inc"
)

// PaymentMethod identifies how a portion of a sale is paid.
type PaymentMethod string

const (
	PaymentCash         PaymentMethod = "cash"
	PaymentNequi        PaymentMethod = "nequi"
	PaymentDaviplata    PaymentMethod = "daviplata"
	PaymentBreB         PaymentMethod = "bre_b"
	PaymentBankTransfer PaymentMethod = "bank_transfer"
	PaymentDebitCard    PaymentMethod = "debit_card"
	PaymentCreditCard   PaymentMethod = "credit_card"
	// PaymentStoreCredit spends the customer's balance with the store.
	PaymentStoreCredit PaymentMethod = "store_credit"
	// PaymentOnAccount leaves the amount as a debt of the customer.
	PaymentOnAccount PaymentMethod = "on_account"
)

// LineInput is a single item being priced in a POS sale.
type LineInput struct {
	// QtyMilli is the quantity in thousandths (1000 = 1.000, 375 = 0.375).
	QtyMilli int64
	// UnitPriceCents is the price per whole unit in minor units (cents).
	UnitPriceCents int64
	// TaxType is the catalog tax classification for this item.
	TaxType TaxType
	// TaxRateBps is the tax rate in basis points (1900 = 19.00%, 500 = 5.00%).
	TaxRateBps int64
	// PriceIncludesTax reports whether UnitPriceCents already includes tax.
	PriceIncludesTax bool
	// DiscountCents is the line's own discount, an amount for the whole line in
	// the same terms as UnitPriceCents. It is taken off before taxes.
	DiscountCents int64
}

// LineTotals holds the calculated tax breakdown for one sale line.
// TaxRateBps is the effective rate applied (0 for IVA lines under TaxRegimeNoResponsable).
type LineTotals struct {
	TaxType    TaxType
	TaxRateBps int64
	// GrossCents is quantity times unit price, before any discount.
	GrossCents int64
	// SaleDiscountCents is the line's share of the discount on the whole sale.
	SaleDiscountCents int64
	TaxBaseCents      int64
	TaxAmountCents    int64
	LineTotalCents    int64
}

// SaleTotals aggregates line calculations for a sale.
type SaleTotals struct {
	Lines         []LineTotals
	SubtotalCents int64
	TaxTotalCents int64
	TotalCents    int64
}

// PaymentInput is one applied payment entry in a sale.
type PaymentInput struct {
	Method      PaymentMethod
	AmountCents int64
}

// PaymentSummary is the validated reconciliation of a sale's payments.
type PaymentSummary struct {
	TotalPaidCents    int64
	CashPaidCents     int64
	NonCashPaidCents  int64
	CashRoundingCents int64
}

// CalculateSale computes per-line half-up tax breakdowns and sale totals.
// When regime is TaxRegimeNoResponsable, IVA lines (iva_5, iva_19) are billed
// at 0% with zero tax discriminated.
func CalculateSale(regime TaxRegime, lines []LineInput) (SaleTotals, error) {
	return CalculateDiscountedSale(regime, lines, 0)
}

// CalculateDiscountedSale is CalculateSale with saleDiscountCents taken off the
// whole sale. The discount is split among the lines in proportion to their
// amounts after their own discounts (see SplitDiscount), before taxes.
func CalculateDiscountedSale(regime TaxRegime, lines []LineInput, saleDiscountCents int64) (SaleTotals, error) {
	if regime != TaxRegimeResponsableIVA && regime != TaxRegimeNoResponsable {
		return SaleTotals{}, fmt.Errorf("%w: %q", ErrInvalidTaxRegime, regime)
	}
	if len(lines) == 0 {
		return SaleTotals{}, ErrEmptySale
	}

	amounts := make([]int64, len(lines))
	for i, line := range lines {
		gross, err := checkLine(line)
		if err != nil {
			return SaleTotals{}, fmt.Errorf("line %d: %w", i, err)
		}
		amounts[i] = gross - line.DiscountCents
	}
	shares, err := SplitDiscount(saleDiscountCents, amounts)
	if err != nil {
		return SaleTotals{}, err
	}

	out := SaleTotals{Lines: make([]LineTotals, 0, len(lines))}
	for i, line := range lines {
		if err := appendLine(&out, regime, line, shares[i]); err != nil {
			return SaleTotals{}, fmt.Errorf("line %d: %w", i, err)
		}
	}

	return out, nil
}

// PercentCents returns bps of amountCents, rounded half up to a cent.
func PercentCents(amountCents, bps int64) (int64, error) {
	return mulDivHalfUp(amountCents, bps, RateScale)
}

// SalePercentCents returns bps of what lines cost after their own discounts:
// the discount to give CalculateDiscountedSale for a percentage off the sale.
func SalePercentCents(lines []LineInput, bps int64) (int64, error) {
	var total int64
	for i, line := range lines {
		gross, err := checkLine(line)
		if err != nil {
			return 0, fmt.Errorf("line %d: %w", i, err)
		}
		if total, err = addChecked(total, gross-line.DiscountCents); err != nil {
			return 0, err
		}
	}
	return PercentCents(total, bps)
}

// WithinDiscountLimit reports whether no line of totals has more than limitBps
// off its list price, between its own discount and its share of the sale's. It
// looks at each line because giving one product away is a small discount on a
// large sale. A line's own discount may reach the limit rounded to a cent, as a
// percentage does. Only a share of the sale's discount may take the line less
// than one and a half cents over: a percentage off the sale rounds up by up to
// half a cent, and splitting it rounds a share up by less than one more.
func WithinDiscountLimit(lines []LineInput, totals SaleTotals, limitBps int64) bool {
	twice := big.NewInt(2 * RateScale)
	tolerance := big.NewInt(3 * RateScale)
	for i, lt := range totals.Lines {
		own, err := PercentCents(lt.GrossCents, limitBps)
		if err != nil || lines[i].DiscountCents > own {
			return false
		}
		if lt.SaleDiscountCents == 0 {
			continue
		}
		if limitBps == 0 {
			return false
		}
		discount := new(big.Int).Add(big.NewInt(lines[i].DiscountCents), big.NewInt(lt.SaleDiscountCents))
		// discount < gross * limitBps / RateScale + 1.5, without rounding.
		allowed := new(big.Int).Mul(big.NewInt(lt.GrossCents), big.NewInt(2*limitBps))
		if discount.Mul(discount, twice).Cmp(allowed.Add(allowed, tolerance)) >= 0 {
			return false
		}
	}
	return true
}

// LineAmountCents returns quantity times unit price, rounded half up to a
// cent, as PostgreSQL rounds round(quantity * price).
func LineAmountCents(qtyMilli, unitPriceCents int64) (int64, error) {
	return mulDivHalfUp(unitPriceCents, qtyMilli, QtyScale)
}

// SplitDiscount splits discountCents among amounts in proportion to each one,
// by largest remainder: every share is between zero and its amount, and the
// shares add up to discountCents exactly. Ties go to the earlier amount.
func SplitDiscount(discountCents int64, amounts []int64) ([]int64, error) {
	var total int64
	for _, a := range amounts {
		if a < 0 {
			return nil, ErrInvalidAmount
		}
		var err error
		if total, err = addChecked(total, a); err != nil {
			return nil, err
		}
	}
	switch {
	case discountCents < 0:
		return nil, ErrInvalidAmount
	case discountCents > total:
		return nil, ErrDiscountTooLarge
	}

	shares := make([]int64, len(amounts))
	if discountCents == 0 {
		return shares, nil
	}
	remainders := make([]*big.Int, len(amounts))
	left := discountCents
	den := big.NewInt(total)
	for i, a := range amounts {
		q, r := new(big.Int).QuoRem(new(big.Int).Mul(big.NewInt(discountCents), big.NewInt(a)), den, new(big.Int))
		shares[i], remainders[i] = q.Int64(), r
		left -= shares[i]
	}
	// left is the sum of the fractional parts, so fewer amounts than there are
	// non-zero remainders get one more cent, and none goes over its amount.
	order := make([]int, len(amounts))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return remainders[b].Cmp(remainders[a]) })
	for _, i := range order[:left] {
		shares[i]++
	}
	return shares, nil
}

// ChargedTax is a tax a line pays, as stored in sale_item_taxes.
type ChargedTax struct {
	// Code is "iva" or "inc".
	Code        string
	RateBps     int64
	BaseCents   int64
	AmountCents int64
}

// ChargedTaxes returns the taxes line pays under regime. An excluido line pays
// none and an exento line pays IVA at 0%. IVA is never charged under
// TaxRegimeNoResponsable, while INC always is.
func ChargedTaxes(regime TaxRegime, line LineTotals) []ChargedTax {
	code := "iva"
	switch {
	case line.TaxType == TaxINC:
		code = "inc"
	case line.TaxType == TaxExcluido || regime == TaxRegimeNoResponsable:
		return nil
	}
	return []ChargedTax{{
		Code: code, RateBps: line.TaxRateBps, BaseCents: line.TaxBaseCents, AmountCents: line.TaxAmountCents,
	}}
}

func appendLine(out *SaleTotals, regime TaxRegime, line LineInput, saleDiscountCents int64) error {
	lt, err := calculateLine(regime, line, saleDiscountCents)
	if err != nil {
		return err
	}
	subtotal, err := addChecked(out.SubtotalCents, lt.TaxBaseCents)
	if err != nil {
		return err
	}
	taxTotal, err := addChecked(out.TaxTotalCents, lt.TaxAmountCents)
	if err != nil {
		return err
	}
	total, err := addChecked(out.TotalCents, lt.LineTotalCents)
	if err != nil {
		return err
	}
	out.Lines = append(out.Lines, lt)
	out.SubtotalCents = subtotal
	out.TaxTotalCents = taxTotal
	out.TotalCents = total
	return nil
}

// checkLine validates line and returns its amount before discounts.
func checkLine(line LineInput) (int64, error) {
	if line.QtyMilli <= 0 {
		return 0, ErrInvalidQuantity
	}
	if line.UnitPriceCents < 0 || line.DiscountCents < 0 {
		return 0, ErrInvalidAmount
	}
	if err := ValidateTax(line.TaxType, line.TaxRateBps); err != nil {
		return 0, err
	}
	gross, err := LineAmountCents(line.QtyMilli, line.UnitPriceCents)
	if err != nil {
		return 0, err
	}
	if line.DiscountCents > gross {
		return 0, ErrDiscountTooLarge
	}
	return gross, nil
}

func calculateLine(regime TaxRegime, line LineInput, saleDiscountCents int64) (LineTotals, error) {
	gross, err := checkLine(line)
	if err != nil {
		return LineTotals{}, err
	}
	lineAmount := gross - line.DiscountCents - saleDiscountCents
	if saleDiscountCents < 0 || lineAmount < 0 {
		return LineTotals{}, ErrDiscountTooLarge
	}

	effectiveRate := line.TaxRateBps
	if regime == TaxRegimeNoResponsable && (line.TaxType == TaxIVA5 || line.TaxType == TaxIVA19) {
		effectiveRate = 0
	}

	var base, tax, lineTotal int64
	switch {
	case effectiveRate == 0:
		base, tax, lineTotal = lineAmount, 0, lineAmount
	case line.PriceIncludesTax:
		base, err = mulDivHalfUp(lineAmount, RateScale, RateScale+effectiveRate)
		if err != nil {
			return LineTotals{}, err
		}
		tax = lineAmount - base
		lineTotal = lineAmount
	default:
		base = lineAmount
		tax, err = mulDivHalfUp(lineAmount, effectiveRate, RateScale)
		if err != nil {
			return LineTotals{}, err
		}
		lineTotal, err = addChecked(base, tax)
		if err != nil {
			return LineTotals{}, err
		}
	}

	return LineTotals{
		TaxType:           line.TaxType,
		TaxRateBps:        effectiveRate,
		GrossCents:        gross,
		SaleDiscountCents: saleDiscountCents,
		TaxBaseCents:      base,
		TaxAmountCents:    tax,
		LineTotalCents:    lineTotal,
	}, nil
}

// RoundCash50Delta returns the signed adjustment in cents needed to round a
// positive COP cash amount to the nearest $50 COP (5000 cents) using half-up
// rounding. Any positive amount in (0, 5000) rounds up to $50 COP so cash due
// is never rounded down to zero.
func RoundCash50Delta(amountCents int64) int64 {
	if amountCents <= 0 {
		return 0
	}
	if amountCents < CashRoundingStepCents {
		return CashRoundingStepCents - amountCents
	}

	rem := amountCents % CashRoundingStepCents
	if rem == 0 {
		return 0
	}
	if rem < CashRoundingStepCents/2 {
		return -rem
	}
	return CashRoundingStepCents - rem
}

// ValidatePayments checks mixed or single-method applied payments against
// totalCents. Cash rounding to $50 COP applies only to the remaining cash
// portion when a cash payment is present; digital-only sales require an exact
// match with zero rounding.
func ValidatePayments(totalCents int64, payments []PaymentInput) (PaymentSummary, error) {
	if totalCents < 0 {
		return PaymentSummary{}, ErrInvalidAmount
	}
	if totalCents == 0 {
		if len(payments) > 0 {
			return PaymentSummary{}, ErrPaymentMismatch
		}
		return PaymentSummary{}, nil
	}
	if len(payments) == 0 {
		return PaymentSummary{}, ErrEmptyPayments
	}

	var cashSum, nonCashSum int64
	for i, p := range payments {
		if !isValidPaymentMethod(p.Method) {
			return PaymentSummary{}, fmt.Errorf("payment %d: %w: %q", i, ErrInvalidPaymentMethod, p.Method)
		}
		if p.AmountCents <= 0 {
			return PaymentSummary{}, fmt.Errorf("payment %d: %w", i, ErrInvalidPaymentAmount)
		}
		var err error
		if p.Method == PaymentCash {
			cashSum, err = addChecked(cashSum, p.AmountCents)
		} else {
			nonCashSum, err = addChecked(nonCashSum, p.AmountCents)
		}
		if err != nil {
			return PaymentSummary{}, fmt.Errorf("payment %d: %w", i, err)
		}
	}

	if nonCashSum > totalCents {
		return PaymentSummary{}, ErrPaymentMismatch
	}

	var cashRounding int64
	if cashSum > 0 {
		cashRounding = RoundCash50Delta(totalCents - nonCashSum)
	}

	totalPaid, err := addChecked(cashSum, nonCashSum)
	if err != nil {
		return PaymentSummary{}, err
	}
	expectedTotal, err := addChecked(totalCents, cashRounding)
	if err != nil {
		return PaymentSummary{}, err
	}
	if totalPaid != expectedTotal {
		return PaymentSummary{}, ErrPaymentMismatch
	}

	return PaymentSummary{
		TotalPaidCents:    totalPaid,
		CashPaidCents:     cashSum,
		NonCashPaidCents:  nonCashSum,
		CashRoundingCents: cashRounding,
	}, nil
}

var fixedTaxRates = map[TaxType]int64{
	TaxExcluido: 0,
	TaxExento:   0,
	TaxIVA5:     500,
	TaxIVA19:    1900,
}

// IsValidTaxType reports whether t is one of Kipu's supported Colombian tax types.
func IsValidTaxType(t TaxType) bool {
	if _, ok := fixedTaxRates[t]; ok {
		return true
	}
	return t == TaxINC
}

// FixedTaxRate returns the only rate in basis points that t allows. It reports
// false for inc, whose rate depends on the good, and for unknown types.
func FixedTaxRate(t TaxType) (int64, bool) {
	rate, ok := fixedTaxRates[t]
	return rate, ok
}

// ValidateTax checks that t is a valid Colombian tax type and rateBps matches
// its allowed rate in basis points (1900 = 19.00%).
func ValidateTax(t TaxType, rateBps int64) error {
	if want, ok := fixedTaxRates[t]; ok {
		if rateBps != want {
			return fmt.Errorf("%w: %s requires rate %d, got %d", ErrInvalidTaxRate, t, want, rateBps)
		}
		return nil
	}
	if t == TaxINC {
		if rateBps <= 0 || rateBps > RateScale {
			return fmt.Errorf("%w: %s requires rate in (0, %d], got %d", ErrInvalidTaxRate, t, RateScale, rateBps)
		}
		return nil
	}
	return fmt.Errorf("%w: %q", ErrInvalidTaxType, t)
}

func isValidPaymentMethod(m PaymentMethod) bool {
	switch m {
	case PaymentCash, PaymentNequi, PaymentDaviplata, PaymentBreB,
		PaymentBankTransfer, PaymentDebitCard, PaymentCreditCard,
		PaymentStoreCredit, PaymentOnAccount:
		return true
	default:
		return false
	}
}

func addChecked(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrAmountOverflow
	}
	return a + b, nil
}

// mulDivHalfUp computes (a * b) / denom with symmetric half-up rounding using
// arbitrary-precision intermediates and returns ErrAmountOverflow if the
// rounded result does not fit in int64.
func mulDivHalfUp(a, b, denom int64) (int64, error) {
	num := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	negative := num.Sign() < 0
	if negative {
		num.Neg(num)
	}

	d := big.NewInt(denom)
	two := big.NewInt(2)
	// (2*|a*b| + denom) / (2*denom)
	num.Mul(num, two)
	num.Add(num, d)
	den := new(big.Int).Mul(d, two)
	num.Quo(num, den)

	if negative {
		num.Neg(num)
	}
	if !num.IsInt64() {
		return 0, ErrAmountOverflow
	}
	return num.Int64(), nil
}
