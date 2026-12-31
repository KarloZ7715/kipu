// Exact port of backend/internal/pos/pricing.go. The server recomputes every
// sale and rejects another total, so change both together. The cases in
// backend/internal/pos/testdata/pricing_cases.json run against the two.
import { mulDivHalfUp, type TaxType } from '@/lib/money'

export { mulDivHalfUp }

export const QTY_SCALE = 1_000n
export const RATE_SCALE = 10_000n
export const CASH_ROUNDING_STEP_CENTS = 5_000n
const MAX_INT64 = 9_223_372_036_854_775_807n

export type TaxRegime = 'responsable_iva' | 'no_responsable'

export type PosMathErrorCode =
  | 'invalid_tax_regime'
  | 'invalid_tax_type'
  | 'invalid_tax_rate'
  | 'invalid_quantity'
  | 'invalid_amount'
  | 'amount_overflow'
  | 'empty_sale'
  | 'discount_too_large'

export class PosMathError extends Error {
  readonly code: PosMathErrorCode

  constructor(code: PosMathErrorCode) {
    super(`pos: ${code}`)
    this.code = code
  }
}

export type LineInput = {
  /** Thousandths: 375n is 0.375. */
  qtyMilli: bigint
  unitPriceCents: bigint
  taxType: TaxType
  /** Basis points: 1900n is 19 %. */
  taxRateBps: bigint
  priceIncludesTax: boolean
  discountCents?: bigint
}

export type LineTotals = {
  taxType: TaxType
  /** The rate applied: 0 for IVA lines of a no_responsable business. */
  taxRateBps: bigint
  grossCents: bigint
  saleDiscountCents: bigint
  taxBaseCents: bigint
  taxAmountCents: bigint
  lineTotalCents: bigint
}

export type SaleTotals = {
  lines: LineTotals[]
  subtotalCents: bigint
  taxTotalCents: bigint
  totalCents: bigint
}

function checked(value: bigint): bigint {
  if (value > MAX_INT64 || value < -MAX_INT64 - 1n) {
    throw new PosMathError('amount_overflow')
  }
  return value
}

const FIXED_TAX_RATES: Partial<Record<TaxType, bigint>> = {
  excluido: 0n,
  exento: 0n,
  iva_5: 500n,
  iva_19: 1_900n,
}

function validateTax(taxType: TaxType, rateBps: bigint): void {
  const fixed = FIXED_TAX_RATES[taxType]
  if (fixed !== undefined) {
    if (rateBps !== fixed) throw new PosMathError('invalid_tax_rate')
    return
  }
  if (taxType !== 'inc') throw new PosMathError('invalid_tax_type')
  if (rateBps <= 0n || rateBps > RATE_SCALE) {
    throw new PosMathError('invalid_tax_rate')
  }
}

/** Quantity times unit price, rounded half up to a cent. */
export function lineAmountCents(
  qtyMilli: bigint,
  unitPriceCents: bigint,
): bigint {
  return checked(mulDivHalfUp(unitPriceCents, qtyMilli, QTY_SCALE))
}

/** `bps` of an amount, rounded half up to a cent. */
export function percentCents(amountCents: bigint, bps: bigint): bigint {
  return checked(mulDivHalfUp(amountCents, bps, RATE_SCALE))
}

function checkLine(line: LineInput): bigint {
  const discount = line.discountCents ?? 0n
  if (line.qtyMilli <= 0n) throw new PosMathError('invalid_quantity')
  if (line.unitPriceCents < 0n || discount < 0n) {
    throw new PosMathError('invalid_amount')
  }
  validateTax(line.taxType, line.taxRateBps)
  const gross = lineAmountCents(line.qtyMilli, line.unitPriceCents)
  if (discount > gross) throw new PosMathError('discount_too_large')
  return gross
}

/** A percentage off the sale, taken after the lines' own discounts. */
export function salePercentCents(lines: LineInput[], bps: bigint): bigint {
  let total = 0n
  for (const line of lines) {
    total = checked(total + checkLine(line) - (line.discountCents ?? 0n))
  }
  return percentCents(total, bps)
}

/**
 * Splits a discount in proportion to each amount, by largest remainder. Ties go
 * to the earlier amount.
 */
export function splitDiscount(
  discountCents: bigint,
  amounts: bigint[],
): bigint[] {
  let total = 0n
  for (const amount of amounts) {
    if (amount < 0n) throw new PosMathError('invalid_amount')
    total = checked(total + amount)
  }
  if (discountCents < 0n) throw new PosMathError('invalid_amount')
  if (discountCents > total) throw new PosMathError('discount_too_large')

  const shares = amounts.map(() => 0n)
  if (discountCents === 0n) return shares
  const remainders: bigint[] = []
  let left = discountCents
  amounts.forEach((amount, i) => {
    const product = discountCents * amount
    shares[i] = product / total
    remainders[i] = product % total
    left -= shares[i]
  })
  // Array.prototype.sort is stable, as slices.SortStableFunc is.
  const order = amounts
    .map((_, i) => i)
    .sort((a, b) =>
      remainders[b] > remainders[a]
        ? 1
        : remainders[b] < remainders[a]
          ? -1
          : 0,
    )
  for (const i of order.slice(0, Number(left))) shares[i] += 1n
  return shares
}

function calculateLine(
  regime: TaxRegime,
  line: LineInput,
  saleDiscountCents: bigint,
): LineTotals {
  const gross = checkLine(line)
  const amount = gross - (line.discountCents ?? 0n) - saleDiscountCents
  if (saleDiscountCents < 0n || amount < 0n) {
    throw new PosMathError('discount_too_large')
  }
  const isIva = line.taxType === 'iva_5' || line.taxType === 'iva_19'
  const rate = regime === 'no_responsable' && isIva ? 0n : line.taxRateBps

  let base = amount
  let tax = 0n
  let total = amount
  if (rate !== 0n) {
    if (line.priceIncludesTax) {
      base = checked(mulDivHalfUp(amount, RATE_SCALE, RATE_SCALE + rate))
      tax = amount - base
    } else {
      tax = checked(mulDivHalfUp(amount, rate, RATE_SCALE))
      total = checked(base + tax)
    }
  }
  return {
    taxType: line.taxType,
    taxRateBps: rate,
    grossCents: gross,
    saleDiscountCents,
    taxBaseCents: base,
    taxAmountCents: tax,
    lineTotalCents: total,
  }
}

/** CalculateDiscountedSale of the backend; with no discount, CalculateSale. */
export function calculateSale(
  regime: TaxRegime,
  lines: LineInput[],
  saleDiscountCents = 0n,
): SaleTotals {
  if (regime !== 'responsable_iva' && regime !== 'no_responsable') {
    throw new PosMathError('invalid_tax_regime')
  }
  if (lines.length === 0) throw new PosMathError('empty_sale')
  const amounts = lines.map(
    (line) => checkLine(line) - (line.discountCents ?? 0n),
  )
  const shares = splitDiscount(saleDiscountCents, amounts)

  const out: SaleTotals = {
    lines: [],
    subtotalCents: 0n,
    taxTotalCents: 0n,
    totalCents: 0n,
  }
  lines.forEach((line, i) => {
    const totals = calculateLine(regime, line, shares[i])
    out.lines.push(totals)
    out.subtotalCents = checked(out.subtotalCents + totals.taxBaseCents)
    out.taxTotalCents = checked(out.taxTotalCents + totals.taxAmountCents)
    out.totalCents = checked(out.totalCents + totals.lineTotalCents)
  })
  return out
}

/**
 * Whether no line has more than `limitBps` off its list price, between its own
 * discount and its share of the sale's. A share of the sale's discount may take
 * a line less than one and a half cents over, from rounding.
 */
export function withinDiscountLimit(
  lines: LineInput[],
  totals: SaleTotals,
  limitBps: bigint,
): boolean {
  return totals.lines.every((line, i) => {
    const own = lines[i].discountCents ?? 0n
    if (own > percentCents(line.grossCents, limitBps)) return false
    if (line.saleDiscountCents === 0n) return true
    if (limitBps === 0n) return false
    // discount < gross * limitBps / RATE_SCALE + 1.5, without rounding.
    return (
      (own + line.saleDiscountCents) * 2n * RATE_SCALE <
      line.grossCents * 2n * limitBps + 3n * RATE_SCALE
    )
  })
}

/**
 * Signed adjustment that rounds a cash amount to the nearest $ 50. An amount
 * under $ 50 rounds up, so cash due is never zero.
 */
export function roundCash50Delta(amountCents: bigint): bigint {
  if (amountCents <= 0n) return 0n
  if (amountCents < CASH_ROUNDING_STEP_CENTS) {
    return CASH_ROUNDING_STEP_CENTS - amountCents
  }
  const rem = amountCents % CASH_ROUNDING_STEP_CENTS
  if (rem === 0n) return 0n
  return rem < CASH_ROUNDING_STEP_CENTS / 2n
    ? -rem
    : CASH_ROUNDING_STEP_CENTS - rem
}
