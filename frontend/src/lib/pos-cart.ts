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
  lineAmountCents,
  percentCents,
  roundCash50Delta,
  salePercentCents,
  type SaleTotals,
  type TaxRegime,
} from '@/lib/pos-math'
import { milliToQtyString } from '@/lib/kardex'
import {
  DISCOUNT_ERRORS,
  discountFields,
  parseDiscount,
} from '@/lib/pos-discount'
import { baseQtyMilli, picksMilli } from '@/lib/pos-lots'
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
    cart: {
      ...cart,
      saleDiscount: cart.lines.length ? cart.saleDiscount : null,
      lines: [...cart.lines, line],
    },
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
    lines: cart.lines.map((l) => {
      if (l.key !== key) return l
      // Picks add up to one presentation and quantity; another drops them.
      const stale =
        (patch.quantityRaw !== undefined &&
          patch.quantityRaw !== l.quantityRaw) ||
        (patch.presentationId !== undefined &&
          patch.presentationId !== l.presentationId)
      return { ...l, ...(stale && { picks: null }), ...patch }
    }),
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
  /** With the line's own discount, before its share of the sale's. */
  totals: LineTotals | null
  error: string | null
}

/** Lots matter for lot-tracked products, and for picks that must be undone. */
export const hasLotChoice = (priced: PricedLine) =>
  Boolean(priced.item?.requires_lot || priced.line.picks)

export const lineName = (priced: PricedLine) =>
  priced.item?.product_name ??
  priced.line.productName ??
  'Producto retirado del catálogo'

export type PricedCart = {
  lines: PricedLine[]
  /** Of the lines that could be priced, with every discount. */
  totals: SaleTotals | null
  /** The priced lines, in the order of `totals.lines`. */
  inputs: LineInput[]
  /** What the total would be without the discount on the sale. */
  beforeSaleDiscountCents: bigint
  saleDiscountError: string | null
  /** Every line and discount is valid, so it can be charged. */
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

/** The line's own discount in cents, or why it cannot be applied. */
function lineDiscount(
  line: PosCartLine,
  input: LineInput,
): { cents: bigint; error: string | null } {
  const parsed = parseDiscount(line.discount)
  if (parsed === undefined) return { cents: 0n, error: null }
  if (parsed === null) {
    return { cents: 0n, error: DISCOUNT_ERRORS[line.discount!.kind] }
  }
  const gross = lineAmountCents(input.qtyMilli, input.unitPriceCents)
  if (parsed.kind === 'percent') {
    return { cents: percentCents(gross, parsed.bps), error: null }
  }
  return parsed.cents > gross
    ? { cents: 0n, error: 'El descuento supera el valor de la línea.' }
    : { cents: parsed.cents, error: null }
}

/** The discount on the whole sale in cents, or why it cannot be applied. */
function saleDiscountOf(
  cart: PosCart,
  inputs: LineInput[],
): { cents: bigint; error: string | null } {
  const parsed = parseDiscount(cart.saleDiscount)
  if (parsed === undefined) return { cents: 0n, error: null }
  if (parsed === null) {
    return { cents: 0n, error: DISCOUNT_ERRORS[cart.saleDiscount!.kind] }
  }
  if (parsed.kind === 'percent') {
    return { cents: salePercentCents(inputs, parsed.bps), error: null }
  }
  const amount = inputs.reduce(
    (sum, i) =>
      sum +
      lineAmountCents(i.qtyMilli, i.unitPriceCents) -
      (i.discountCents ?? 0n),
    0n,
  )
  return parsed.cents > amount
    ? { cents: 0n, error: 'El descuento supera el valor de la venta.' }
    : { cents: parsed.cents, error: null }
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
    } else if (
      line.picks &&
      (!item.requires_lot ||
        picksMilli(line.picks) !== baseQtyMilli(qty, item.conversion_factor))
    ) {
      error = 'Vuelve a elegir el lote.'
    } else {
      input = lineInput(item, qty)
      try {
        // Alone first, so one bad line does not hide the others' totals.
        if (input) calculateSale(regime, [input])
      } catch {
        input = null
      }
      if (input) {
        const discount = lineDiscount(line, input)
        input = { ...input, discountCents: discount.cents }
        error = discount.error
      } else error = 'La cantidad supera el máximo permitido.'
    }
    if (input) {
      slots.push(priced.length)
      inputs.push(input)
    }
    priced.push({ line, item, totals: null, error })
  }

  let totals: SaleTotals | null = null
  let beforeSaleDiscountCents = 0n
  let saleDiscountError: string | null = null
  if (inputs.length > 0) {
    try {
      const before = calculateSale(regime, inputs)
      before.lines.forEach((t, i) => {
        priced[slots[i]].totals = t
      })
      beforeSaleDiscountCents = before.totalCents
      const discount = saleDiscountOf(cart, inputs)
      saleDiscountError = discount.error
      totals = calculateSale(regime, inputs, discount.cents)
      if (before.totalCents > MAX_CENTS) totals = null
    } catch {
      totals = null
    }
  }
  return {
    lines: priced,
    totals,
    inputs,
    beforeSaleDiscountCents,
    saleDiscountError,
    chargeable:
      totals !== null &&
      saleDiscountError === null &&
      priced.length > 0 &&
      priced.every((p) => p.error === null),
  }
}

/** What cash pays: the total rounded to $ 50. */
export function cashDueCents(totalCents: bigint): bigint {
  return totalCents + roundCash50Delta(totalCents)
}

/** The body of POST /sales, without the PIN that may approve it. */
export function buildSale(
  cart: PosCart,
  sessionId: string,
  totalCents: bigint,
  payments: SalePayload['payments'],
  buyer?: SalePayload['buyer'],
): SalePayload {
  return {
    client_sale_id: cart.clientSaleId,
    session_id: sessionId,
    total_cents: Number(totalCents),
    items: cart.lines.map((line) => ({
      presentation_id: line.presentationId,
      quantity: milliToQtyString(parseSaleQuantity(line.quantityRaw)!),
      ...discountFields(line.discount),
      ...(line.picks && {
        picks: line.picks.map((pick) => ({
          batch_id: pick.batchId,
          quantity: milliToQtyString(parseQuantityInput(pick.quantityRaw)!),
        })),
      }),
    })),
    ...discountFields(cart.saleDiscount),
    payments,
    ...(buyer && { buyer }),
  }
}
