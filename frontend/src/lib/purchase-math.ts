// Exact line amounts of a purchase, mirroring computeLineAmounts and splitTax in
// backend/internal/purchasing/math.go. Everything is BigInt: cents, thousandths
// of a presentation, and basis points.
import { mulDivHalfUp, type TaxType } from '@/lib/money'

const QTY_SCALE = 1_000n
const RATE_SCALE = 10_000n
/** inventory.MaxMoneyCents, which is Number.MAX_SAFE_INTEGER. */
export const MAX_MONEY_CENTS = 9_007_199_254_740_991n
const MAX_BASE_QTY_MILLI = 99_999_999_999_999n

export type LineInput = {
  qtyMilli: bigint
  factorMilli: bigint
  unitCostCents: bigint
  rateBps: bigint
  includesTax: boolean
}

export type LineAmounts = {
  baseCents: bigint
  taxCents: bigint
  totalCents: bigint
  /** Base units that enter stock, in thousandths. */
  baseQtyMilli: bigint
}

export type LineError = 'indivisible' | 'out_of_range'

export type LineResult =
  | ({ ok: true } & LineAmounts)
  | { ok: false; error: LineError }

export function computeLine({
  qtyMilli,
  factorMilli,
  unitCostCents,
  rateBps,
  includesTax,
}: LineInput): LineResult {
  if ((qtyMilli * factorMilli) % QTY_SCALE !== 0n) {
    return { ok: false, error: 'indivisible' }
  }
  const baseQtyMilli = (qtyMilli * factorMilli) / QTY_SCALE

  const gross = mulDivHalfUp(qtyMilli, unitCostCents, QTY_SCALE)
  let base = gross
  let tax = 0n
  if (rateBps !== 0n) {
    if (includesTax) {
      base = mulDivHalfUp(gross, RATE_SCALE, RATE_SCALE + rateBps)
      tax = gross - base
    } else {
      tax = mulDivHalfUp(gross, rateBps, RATE_SCALE)
    }
  }
  const total = base + tax

  if (
    qtyMilli <= 0n ||
    baseQtyMilli <= 0n ||
    baseQtyMilli > MAX_BASE_QTY_MILLI ||
    unitCostCents > MAX_MONEY_CENTS ||
    total > MAX_MONEY_CENTS
  ) {
    return { ok: false, error: 'out_of_range' }
  }
  return {
    ok: true,
    baseCents: base,
    taxCents: tax,
    totalCents: total,
    baseQtyMilli,
  }
}

export type PurchaseTotals = {
  subtotalCents: bigint
  ivaCents: bigint
  incCents: bigint
  totalCents: bigint
}

/** Adds up lines that were already rounded one by one. */
export function sumLines(
  lines: ReadonlyArray<
    { taxType: TaxType } & Pick<
      LineAmounts,
      'baseCents' | 'taxCents' | 'totalCents'
    >
  >,
): PurchaseTotals {
  const totals: PurchaseTotals = {
    subtotalCents: 0n,
    ivaCents: 0n,
    incCents: 0n,
    totalCents: 0n,
  }
  for (const line of lines) {
    totals.subtotalCents += line.baseCents
    totals.totalCents += line.totalCents
    if (line.taxType === 'inc') totals.incCents += line.taxCents
    else totals.ivaCents += line.taxCents
  }
  return totals
}
