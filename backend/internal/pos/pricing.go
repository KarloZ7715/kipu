// Package pos holds pure point-of-sale calculation and validation logic for
// Colombian taxes, cash rounding, and mixed payments.
package pos

import (
	"errors"
	"fmt"
	"math"
	"math/big"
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
}

// LineTotals holds the calculated tax breakdown for one sale line.
// TaxRateBps is the effective rate applied (0 for IVA lines under TaxRegimeNoResponsable).
type LineTotals struct {
	TaxType        TaxType
	TaxRateBps     int64
	TaxBaseCents   int64
	TaxAmountCents int64
	LineTotalCents int64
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
	if regime != TaxRegimeResponsableIVA && regime != TaxRegimeNoResponsable {
		return SaleTotals{}, fmt.Errorf("%w: %q", ErrInvalidTaxRegime, regime)
	}
	if len(lines) == 0 {
		return SaleTotals{}, ErrEmptySale
	}

	out := SaleTotals{Lines: make([]LineTotals, 0, len(lines))}
	for i, line := range lines {
		lt, err := calculateLine(regime, line)
		if err != nil {
			return SaleTotals{}, fmt.Errorf("line %d: %w", i, err)
		}
		subtotal, err := addChecked(out.SubtotalCents, lt.TaxBaseCents)
		if err != nil {
			return SaleTotals{}, fmt.Errorf("line %d: %w", i, err)
		}
		taxTotal, err := addChecked(out.TaxTotalCents, lt.TaxAmountCents)
		if err != nil {
			return SaleTotals{}, fmt.Errorf("line %d: %w", i, err)
		}
		total, err := addChecked(out.TotalCents, lt.LineTotalCents)
		if err != nil {
			return SaleTotals{}, fmt.Errorf("line %d: %w", i, err)
		}
		out.Lines = append(out.Lines, lt)
		out.SubtotalCents = subtotal
		out.TaxTotalCents = taxTotal
		out.TotalCents = total
	}

	return out, nil
}

func calculateLine(regime TaxRegime, line LineInput) (LineTotals, error) {
	if line.QtyMilli <= 0 {
		return LineTotals{}, ErrInvalidQuantity
	}
	if line.UnitPriceCents < 0 {
		return LineTotals{}, ErrInvalidAmount
	}
	if err := validateTax(line.TaxType, line.TaxRateBps); err != nil {
		return LineTotals{}, err
	}

	effectiveRate := line.TaxRateBps
	if regime == TaxRegimeNoResponsable && (line.TaxType == TaxIVA5 || line.TaxType == TaxIVA19) {
		effectiveRate = 0
	}

	lineAmount, err := mulDivHalfUp(line.UnitPriceCents, line.QtyMilli, QtyScale)
	if err != nil {
		return LineTotals{}, err
	}

	if effectiveRate == 0 {
		return LineTotals{
			TaxType:        line.TaxType,
			TaxRateBps:     0,
			TaxBaseCents:   lineAmount,
			TaxAmountCents: 0,
			LineTotalCents: lineAmount,
		}, nil
	}

	if line.PriceIncludesTax {
		base, err := mulDivHalfUp(lineAmount, RateScale, RateScale+effectiveRate)
		if err != nil {
			return LineTotals{}, err
		}
		return LineTotals{
			TaxType:        line.TaxType,
			TaxRateBps:     effectiveRate,
			TaxBaseCents:   base,
			TaxAmountCents: lineAmount - base,
			LineTotalCents: lineAmount,
		}, nil
	}

	tax, err := mulDivHalfUp(lineAmount, effectiveRate, RateScale)
	if err != nil {
		return LineTotals{}, err
	}
	lineTotal, err := addChecked(lineAmount, tax)
	if err != nil {
		return LineTotals{}, err
	}
	return LineTotals{
		TaxType:        line.TaxType,
		TaxRateBps:     effectiveRate,
		TaxBaseCents:   lineAmount,
		TaxAmountCents: tax,
		LineTotalCents: lineTotal,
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

	rem := amountCents % CashRoundingStepCents
	if rem == 0 {
		return 0
	}

	if rem < CashRoundingStepCents/2 && amountCents >= CashRoundingStepCents {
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
		remainingForCash := totalCents - nonCashSum
		if remainingForCash == 0 {
			return PaymentSummary{}, ErrPaymentMismatch
		}
		cashRounding = RoundCash50Delta(remainingForCash)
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

func validateTax(t TaxType, rateBps int64) error {
	switch t {
	case TaxExcluido, TaxExento:
		if rateBps != 0 {
			return fmt.Errorf("%w: %s requires rate 0, got %d", ErrInvalidTaxRate, t, rateBps)
		}
		return nil
	case TaxIVA5:
		if rateBps != 500 {
			return fmt.Errorf("%w: %s requires rate 500, got %d", ErrInvalidTaxRate, t, rateBps)
		}
		return nil
	case TaxIVA19:
		if rateBps != 1900 {
			return fmt.Errorf("%w: %s requires rate 1900, got %d", ErrInvalidTaxRate, t, rateBps)
		}
		return nil
	case TaxINC:
		if rateBps <= 0 || rateBps > RateScale {
			return fmt.Errorf("%w: %s requires rate in (0, %d], got %d", ErrInvalidTaxRate, t, RateScale, rateBps)
		}
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidTaxType, t)
	}
}

func isValidPaymentMethod(m PaymentMethod) bool {
	switch m {
	case PaymentCash, PaymentNequi, PaymentDaviplata, PaymentBreB,
		PaymentBankTransfer, PaymentDebitCard, PaymentCreditCard:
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
