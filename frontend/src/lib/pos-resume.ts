// What changed while a sale was on hold. Totals never come from here: they are
// always computed from the current catalog.
import type { components } from '@/api/schema'
import { formatCop, parseDecimalToMilli } from '@/lib/money'
import { parseSaleQuantity } from '@/lib/pos-cart'
import type { PosCart } from '@/lib/pos-cart-store'
import type { CatalogIndex } from '@/lib/pos-catalog-db'
import { QTY_SCALE } from '@/lib/pos-math'
import { formatMilli, parseQuantityInput } from '@/lib/stock'

export type Availability = components['schemas']['POSAvailabilityItemBody']

/** Stock can be negative: "-2.000". */
function stockMilli(raw: string): bigint | null {
  const negative = raw.startsWith('-')
  const milli = parseDecimalToMilli(negative ? raw.slice(1) : raw)
  return milli === null ? null : negative ? -milli : milli
}

/**
 * One sentence per change: withdrawn presentations, new prices, and products
 * without enough stock. `availability` is empty when it could not be read.
 */
export function buildResumeChanges(
  cart: PosCart,
  index: CatalogIndex,
  availability: Availability[],
): string[] {
  const changes = new Set<string>()
  /** In base units, over every line of the product. */
  const wanted = new Map<string, { name: string; milli: bigint }>()
  /** Base units picked by hand from each lot, over every line. */
  const picked = new Map<
    string,
    { productId: string; name: string; lotCode: string; milli: bigint }
  >()
  for (const line of cart.lines) {
    const item = index.byPresentation.get(line.presentationId)
    if (!item?.sellable) {
      const name = line.productName ?? 'Un producto'
      changes.add(`${name} ya no está a la venta.`)
      continue
    }
    if (item.sale_price_cents !== line.seenPriceCents) {
      changes.add(
        `${item.product_name}, ${formatCop(line.seenPriceCents)} → ${formatCop(item.sale_price_cents)}.`,
      )
    }
    const quantity = parseSaleQuantity(line.quantityRaw) ?? 0n
    const factor = parseDecimalToMilli(item.conversion_factor) ?? QTY_SCALE
    const before = wanted.get(line.productId)?.milli ?? 0n
    wanted.set(line.productId, {
      name: item.product_name,
      milli: before + (quantity * factor) / QTY_SCALE,
    })
    for (const pick of line.picks ?? []) {
      picked.set(pick.batchId, {
        productId: line.productId,
        name: item.product_name,
        lotCode: pick.lotCode ?? 'elegido',
        milli:
          (picked.get(pick.batchId)?.milli ?? 0n) +
          (parseQuantityInput(pick.quantityRaw) ?? 0n),
      })
    }
  }
  for (const [batchId, pick] of picked) {
    const found = availability.find((a) => a.product_id === pick.productId)
    if (!found) continue
    const lot = found.lots.find((l) => l.batch_id === batchId)
    const left = lot ? (parseDecimalToMilli(lot.quantity) ?? 0n) : 0n
    if (left <= 0n) {
      changes.add(`${pick.name}: el lote ${pick.lotCode} venció o se agotó.`)
    } else if (left < pick.milli) {
      changes.add(
        `${pick.name}: el lote ${pick.lotCode} ya no alcanza, quedan ${formatMilli(left)}.`,
      )
    }
  }
  for (const found of availability) {
    const want = wanted.get(found.product_id)
    if (!want) continue
    const sellable = stockMilli(found.sellable_quantity)
    const short =
      !found.allow_negative_stock && sellable !== null && sellable < want.milli
    if (!found.is_active || (short && sellable <= 0n)) {
      changes.add(`${want.name} está agotado.`)
    } else if (short) {
      changes.add(
        sellable === QTY_SCALE
          ? `${want.name} no alcanza: solo queda 1.`
          : `${want.name} no alcanza: solo quedan ${formatMilli(sellable)}.`,
      )
    }
  }
  return [...changes]
}

/** Records the current prices, so the same change is not reported twice. */
export function markPricesSeen(cart: PosCart, index: CatalogIndex): PosCart {
  return {
    ...cart,
    lines: cart.lines.map((line) => {
      const item = index.byPresentation.get(line.presentationId)
      return item
        ? { ...line, seenPriceCents: item.sale_price_cents }
        : line
    }),
  }
}
