// The lots a cart line was told to take from. Without a choice the server takes
// the lots that expire first, so a line only stores picks chosen by hand.
// Lot quantities are always base units.
import { type BaseUnit, parseDecimalToMilli } from '@/lib/money'
import type { PosCartLine } from '@/lib/pos-cart-store'
import { parseQuantityInput } from '@/lib/stock'

export type LotPick = NonNullable<PosCartLine['picks']>[number]

/** Base units in thousandths, or null when they are not exact. */
export function baseQtyMilli(
  qtyMilli: bigint | null,
  conversionFactor: string,
): bigint | null {
  const factor = parseDecimalToMilli(conversionFactor)
  if (qtyMilli === null || factor === null || factor <= 0n) return null
  const product = qtyMilli * factor
  return product % 1000n === 0n ? product / 1000n : null
}

export const picksMilli = (picks: readonly LotPick[]) =>
  picks.reduce(
    (sum, pick) => sum + (parseQuantityInput(pick.quantityRaw) ?? 0n),
    0n,
  )

export function lotSummary(picks: PosCartLine['picks']): string {
  if (!picks?.length) return 'Lote auto'
  if (picks.length > 1) return `${picks.length} lotes`
  return picks[0].lotCode ?? '1 lote'
}

export type SplitEntry = {
  batchId: string
  lotCode: string
  /** As typed; empty takes nothing from the lot. */
  raw: string
  availableMilli: bigint
}

export type Split = {
  assignedMilli: bigint
  /** Set only when the entries can be applied. */
  picks: LotPick[] | null
  error: string | null
}

/** A typed base-unit quantity; "0.5" is a decimal, as in a line's quantity. */
export function parseLotQuantity(raw: string): bigint | null {
  const trimmed = raw.trim()
  if (!trimmed) return 0n
  return parseQuantityInput(
    trimmed.startsWith('0.') ? trimmed.replace('.', ',') : trimmed,
  )
}

/** Base-unit thousandths as a pick stores them: "1500" for 1500000n. */
export function lotQuantityRaw(milli: bigint): string {
  const decimals = String(milli % 1000n)
    .padStart(3, '0')
    .replace(/0+$/, '')
  return `${milli / 1000n}${decimals && `,${decimals}`}`
}

export function splitLots(
  entries: readonly SplitEntry[],
  requiredMilli: bigint,
): Split {
  let assignedMilli = 0n
  let error: string | null = null
  const picks: LotPick[] = []
  for (const entry of entries) {
    const milli = parseLotQuantity(entry.raw)
    if (milli === null || milli < 0n) {
      error ??= `Revisa la cantidad del lote ${entry.lotCode}.`
      continue
    }
    if (milli > entry.availableMilli) {
      error ??= `El lote ${entry.lotCode} no tiene tanto.`
    }
    assignedMilli += milli
    if (milli > 0n) {
      picks.push({
        batchId: entry.batchId,
        lotCode: entry.lotCode,
        quantityRaw: lotQuantityRaw(milli),
      })
    }
  }
  if (assignedMilli > requiredMilli) error ??= 'Asignaste más de lo que vendes.'
  const ok = error === null && assignedMilli === requiredMilli
  return { assignedMilli, picks: ok ? picks : null, error }
}

/**
 * The presentation quantity that `availableMilli` base units make, as typed in
 * a line, or null when there is no exact one. Products measured in `unit` take
 * only whole presentations; measured ones take up to three decimals.
 */
export function keepQuantityRaw(
  availableMilli: bigint,
  factorMilli: bigint,
  baseUnit: BaseUnit,
): string | null {
  if (availableMilli <= 0n || factorMilli <= 0n) return null
  if (baseUnit === 'unit') {
    return availableMilli % factorMilli === 0n
      ? String(availableMilli / factorMilli)
      : null
  }
  const scaled = availableMilli * 1000n
  return scaled % factorMilli === 0n
    ? lotQuantityRaw(scaled / factorMilli)
    : null
}
