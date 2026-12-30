// What a cart costs and how its lines change. Prices always come from the
// catalog; a cart only says what and how much.
import { type BaseUnit, parseRateToBps } from '@/lib/money'
import type { CatalogIndex, CatalogItem } from '@/lib/pos-catalog-db'
import {
  type PosCart,
  type PosCartLine,
  randomUuid,
  type SalePayload,
} from '@/lib/pos-cart-store'
import {
  calculateSale,
  type LineInput,
  type LineTotals,
  roundCash50Delta,
  type SaleTotals,
  type TaxRegime,
} from '@/lib/pos-math'
import { milliToQtyString } from '@/lib/kardex'
import { formatMilli, parseQuantityInput } from '@/lib/stock'

export const MAX_SALE_LINES = 200
const MAX_CENTS = BigInt(Number.MAX_SAFE_INTEGER)

const BULK_UNITS: BaseUnit[] = ['kg', 'g', 'l', 'ml', 'm']

/** Sold by weight, volume, or length: the cashier types how much. */
export function isBulk(item: CatalogItem): boolean {
  return (
    BULK_UNITS.includes(item.base_unit) &&
    parseQuantityInput(item.conversion_factor.replace('.', ',')) === 1000n
  )
}

/** A positive typed quantity in thousandths, or null. "0.375" is a decimal. */
export function parseSaleQuantity(raw: string): bigint | null {
  const trimmed = raw.trim()
  const milli = parseQuantityInput(
    trimmed.startsWith('0.') ? trimmed.replace('.', ',') : trimmed,
  )
  return milli === null || milli <= 0n ? null : milli
}

const quantityRawOf = (milli: bigint) => formatMilli(milli).replace(/\./g, '')

/** Kept on the line to name it once the catalog drops it. */
const rememberedOf = (item: CatalogItem) => ({
  productName: item.product_name,
  presentationName: item.presentation_name,
  baseUnit: item.base_unit,
})

export function addItem(
  cart: PosCart,
  item: CatalogItem,
): { cart: PosCart; key: string; editQuantity: boolean } | null {
  const bulk = isBulk(item)
  const existing = cart.lines.findLast(
    (l) => l.presentationId === item.presentation_id && !l.picks,
  )
  if (existing) {
    // A weighed product is typed again instead of counted.
    const milli = parseSaleQuantity(existing.quantityRaw) ?? 0n
    const quantityRaw = bulk
      ? existing.quantityRaw
      : quantityRawOf(milli + 1000n)
    return {
      cart: patchLine(cart, existing.key, {
        quantityRaw,
        ...rememberedOf(item),
      }),
      key: existing.key,
      editQuantity: bulk,
    }
  }
  if (cart.lines.length >= MAX_SALE_LINES) return null
  const line: PosCartLine = {
    key: randomUuid(),
    presentationId: item.presentation_id,
    productId: item.product_id,
    quantityRaw: bulk ? '' : '1',
    discount: null,
    picks: null,
    seenPriceCents: item.sale_price_cents,
    ...rememberedOf(item),
  }
  return {
    cart: { ...cart, lines: [...cart.lines, line] },
    key: line.key,
    editQuantity: bulk,
  }
}

/** Adds each item in turn. `left` are those the cart had no room for. */
export function addItems(
  cart: PosCart,
  items: CatalogItem[],
): { cart: PosCart; left: CatalogItem[] } {
  const left: CatalogItem[] = []
  for (const item of items) {
    const added = addItem(cart, item)
    if (added) cart = added.cart
    else left.push(item)
  }
  return { cart, left }
}

export function patchLine(
  cart: PosCart,
  key: string,
  patch: Partial<PosCartLine>,
): PosCart {
  return {
    ...cart,
    lines: cart.lines.map((l) => (l.key === key ? { ...l, ...patch } : l)),
  }
}

/** One more or one less, never down to zero. */
export function stepQuantity(cart: PosCart, key: string, step: 1 | -1): PosCart {
  const line = cart.lines.find((l) => l.key === key)
  if (!line) return cart
  const next =
    (parseSaleQuantity(line.quantityRaw) ?? 0n) + BigInt(step) * 1000n
  return next > 0n
    ? patchLine(cart, key, { quantityRaw: quantityRawOf(next) })
    : cart
}

export function switchPresentation(
  cart: PosCart,
  key: string,
  item: CatalogItem,
): PosCart {
  return patchLine(cart, key, {
    presentationId: item.presentation_id,
    productId: item.product_id,
    picks: null,
    seenPriceCents: item.sale_price_cents,
    ...rememberedOf(item),
  })
}

export function removeLine(cart: PosCart, key: string): PosCart {
  return { ...cart, lines: cart.lines.filter((l) => l.key !== key) }
}

export function restoreLine(
  cart: PosCart,
  line: PosCartLine,
  index: number,
): PosCart {
  if (cart.lines.some((l) => l.key === line.key)) return cart
  const lines = [...cart.lines]
  lines.splice(index, 0, line)
  return { ...cart, lines }
}

export type PricedLine = {
  line: PosCartLine
  /** Undefined when the catalog no longer sells it. */
  item: CatalogItem | undefined
  totals: LineTotals | null
  error: string | null
}

export const lineName = (priced: PricedLine) =>
  priced.item?.product_name ??
  priced.line.productName ??
  'Producto retirado del catálogo'

export type PricedCart = {
  lines: PricedLine[]
  /** Of the lines that could be priced. */
  totals: SaleTotals | null
  /** Every line is priced, so it can be charged. */
  chargeable: boolean
}

function lineInput(item: CatalogItem, qtyMilli: bigint): LineInput | null {
  const rate = parseRateToBps(item.tax_rate)
  if (rate === null || !Number.isSafeInteger(item.sale_price_cents)) return null
  return {
    qtyMilli,
    unitPriceCents: BigInt(item.sale_price_cents),
    taxType: item.tax_type,
    taxRateBps: rate,
    priceIncludesTax: item.price_includes_tax,
  }
}

export function priceCart(
  cart: PosCart,
  index: CatalogIndex,
  regime: TaxRegime,
): PricedCart {
  const inputs: LineInput[] = []
  const priced: PricedLine[] = []
  const slots: number[] = []
  for (const line of cart.lines) {
    const item = index.byPresentation.get(line.presentationId)
    const qty = parseSaleQuantity(line.quantityRaw)
    let error: string | null = null
    let input: LineInput | null = null
    if (!item?.sellable) {
      const swappable = index.byProduct
        .get(line.productId)
        ?.some((s) => s.sellable)
      error = swappable
        ? 'Ya no está a la venta. Cambia la presentación o quítalo.'
        : 'Ya no está a la venta. Quítalo.'
    } else if (qty === null) {
      error = line.quantityRaw.trim()
        ? 'Cantidad no válida. Usa coma para decimales (ej. 2,25).'
        : 'Escribe la cantidad.'
    }
    else {
      input = lineInput(item, qty)
      try {
        // Alone first, so one bad line does not hide the others' totals.
        if (input) calculateSale(regime, [input])
      } catch {
        input = null
      }
      if (!input) error = 'La cantidad supera el máximo permitido.'
    }
    if (input) {
      slots.push(priced.length)
      inputs.push(input)
    }
    priced.push({ line, item, totals: null, error })
  }

  let totals: SaleTotals | null = null
  if (inputs.length > 0) {
    try {
      totals = calculateSale(regime, inputs)
      if (totals.totalCents > MAX_CENTS) totals = null
    } catch {
      totals = null
    }
    totals?.lines.forEach((t, i) => {
      priced[slots[i]].totals = t
    })
  }
  return {
    lines: priced,
    totals,
    chargeable:
      totals !== null &&
      priced.length > 0 &&
      priced.every((p) => p.error === null),
  }
}

/** What cash pays: the total rounded to $ 50. */
export function cashDueCents(totalCents: bigint): bigint {
  return totalCents + roundCash50Delta(totalCents)
}

export function buildCashSale(
  cart: PosCart,
  sessionId: string,
  totalCents: bigint,
  tenderedCents: bigint,
): SalePayload {
  const due = cashDueCents(totalCents)
  return {
    client_sale_id: cart.clientSaleId,
    session_id: sessionId,
    total_cents: Number(totalCents),
    items: cart.lines.map((line) => ({
      presentation_id: line.presentationId,
      quantity: milliToQtyString(parseSaleQuantity(line.quantityRaw)!),
    })),
    payments:
      due === 0n
        ? []
        : [
            {
              method: 'cash',
              amount_cents: Number(due),
              tendered_cents: Number(tenderedCents),
            },
          ],
  }
}
