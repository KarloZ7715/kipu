// What a receipt says about a sale. Every value comes from the stored sale, so
// a reprint always matches the original.
import type { components } from '@/api/schema'
import { formatCop, formatFactor } from '@/lib/money'

export type Sale = components['schemas']['SaleDetailBody']
type SaleItem = Sale['items'][number]
type Seller = Sale['seller']

/** An electronic document that DIAN already accepted. */
export type AcceptedFiscalDocument = {
  /** What it is, such as "Factura electrónica de venta". */
  title: string
  /** Authorized number, with its prefix. */
  number: string
  codeLabel: 'CUFE' | 'CUDE'
  code: string
  /** URL of the QR image. */
  qr: string
}

const DOCUMENT_LABELS: Record<
  Seller['document_type'] | NonNullable<Sale['buyer_id_type']>,
  string
> = {
  nit: 'NIT',
  cc: 'CC',
  ce: 'CE',
  ti: 'TI',
  passport: 'Pasaporte',
  pep: 'PEP',
  ppt: 'PPT',
}

const dateTime = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'America/Bogota',
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
  hour12: true,
})

/** An instant in Colombia, as "29/12/2026, 3:05 p. m.". */
export function formatSaleTime(instant: string): string {
  return dateTime.format(new Date(instant))
}

export function describeSeller(seller: Seller): {
  document: string
  regime: string
} {
  const digit =
    seller.verification_digit === null ? '' : `-${seller.verification_digit}`
  const regime =
    seller.tax_regime === 'responsable_iva'
      ? 'Responsable de IVA'
      : 'No responsable de IVA'
  return {
    document: `${DOCUMENT_LABELS[seller.document_type]} ${seller.document_number}${digit}`,
    regime: seller.is_simple_regime ? `${regime} · Régimen simple` : regime,
  }
}

/** Null for an anonymous buyer. */
export function describeBuyer(sale: Sale): string | null {
  if (!sale.buyer_name || !sale.buyer_id_type) return null
  return `${sale.buyer_name}, ${DOCUMENT_LABELS[sale.buyer_id_type]} ${sale.buyer_id_number}`
}

const NBSP = String.fromCharCode(160)

/** An amount inside a text that may wrap, but never after its "$". */
export function unbroken(cents: number): string {
  return formatCop(cents).replace(' ', NBSP)
}

/** "2 Caja x $ 5.000" */
export function describeQuantity(item: SaleItem): string {
  return `${formatFactor(item.quantity)} ${item.presentation_name} x ${unbroken(item.list_price_cents)}`
}

/** Quantity times price, before discounts and taxes that are not in the price. */
export function lineGrossCents(item: SaleItem): number {
  const charged = item.price_includes_tax
    ? item.line_total_cents
    : item.tax_base_cents
  return charged + item.discount_cents + item.sale_discount_cents
}

export type ReceiptTotals = {
  /** Lines after their own discounts. */
  linesCents: number
  /** Discount on the whole sale. */
  discountCents: number
  /** Taxes on top of the prices that do not include them. */
  addedTaxCents: number
  /** What the customer pays: the total after rounding the cash part. */
  dueCents: number
}

/** linesCents - discountCents + addedTaxCents is always the sale's total. */
export function receiptTotals(sale: Sale): ReceiptTotals {
  let linesCents = 0
  let addedTaxCents = 0
  for (const item of sale.items) {
    linesCents += lineGrossCents(item) - item.discount_cents
    if (!item.price_includes_tax) addedTaxCents += item.tax_amount_cents
  }
  return {
    linesCents,
    discountCents: sale.discount_cents,
    addedTaxCents,
    dueCents: sale.total_cents + sale.cash_rounding_cents,
  }
}

const TAX_LABELS: Record<SaleItem['taxes'][number]['tax_code'], string> = {
  iva: 'IVA',
  inc: 'INC',
  inc_bolsas: 'INC bolsas',
}

export type TaxSummary = {
  label: string
  /** Null for a fixed tax, which has no base. */
  baseCents: number | null
  amountCents: number
}

/** The taxes charged, added up by tax and rate in the order they appear. */
export function summarizeTaxes(sale: Sale): TaxSummary[] {
  const byLabel = new Map<string, TaxSummary>()
  for (const tax of sale.items.flatMap((item) => item.taxes)) {
    const name = TAX_LABELS[tax.tax_code]
    const label =
      tax.rate === null ? name : `${name} ${formatFactor(tax.rate)}%`
    const sum = byLabel.get(label) ?? {
      label,
      baseCents: tax.base_cents === null ? null : 0,
      amountCents: 0,
    }
    if (sum.baseCents !== null) sum.baseCents += tax.base_cents ?? 0
    sum.amountCents += tax.amount_cents
    byLabel.set(label, sum)
  }
  return [...byLabel.values()]
}
