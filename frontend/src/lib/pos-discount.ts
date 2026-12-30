// What a typed discount means. A cart keeps only what was typed; amounts are
// computed from the current prices.
import { parseCopInput, parseRateToBps } from '@/lib/money'
import type { PosDiscount } from '@/lib/pos-cart-store'

export type ParsedDiscount =
  | { kind: 'percent'; bps: bigint }
  | { kind: 'fixed'; cents: bigint }

/** Undefined when there is no discount, null when what was typed is not one. */
export function parseDiscount(
  discount: PosDiscount | null,
): ParsedDiscount | null | undefined {
  const raw = discount?.raw.trim()
  if (!discount || !raw) return undefined
  if (discount.kind === 'percent') {
    const bps = parseRateToBps(raw)
    if (bps === null) return null
    return bps === 0n ? undefined : { kind: 'percent', bps }
  }
  const cents = parseCopInput(raw)
  if (cents === null) return null
  return cents === 0n ? undefined : { kind: 'fixed', cents }
}

export const DISCOUNT_ERRORS = {
  percent: 'Escribe un porcentaje de 0 a 100 (ej. 7,5).',
  fixed: 'Escribe un valor en pesos (ej. 2.000).',
}

/** The fields POST /sales takes for a discount, of a line or of the sale. */
export function discountFields(discount: PosDiscount | null): {
  discount_percent?: string
  discount_cents?: number
} {
  const parsed = parseDiscount(discount)
  if (!parsed) return {}
  if (parsed.kind === 'fixed') return { discount_cents: Number(parsed.cents) }
  const fraction = String(parsed.bps % 100n).padStart(2, '0')
  return { discount_percent: `${parsed.bps / 100n}.${fraction}` }
}

/** "−10 %" or "−$ 2.000", as typed. Null when there is no discount. */
export function discountLabel(discount: PosDiscount | null): string | null {
  const parsed = parseDiscount(discount)
  if (!parsed) return null
  const raw = discount!.raw.trim().replace(/^\$\s*/, '')
  return parsed.kind === 'percent'
    ? `−${raw.replace('.', ',')} %`
    : `−$ ${raw}`
}
