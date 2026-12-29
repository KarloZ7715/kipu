// The purchase being typed: what it holds, how it is validated, and how it maps
// to the API. The rules mirror backend/internal/purchasing.
import type { components } from '@/api/schema'
import {
  addThousandsSeparators,
  type BaseUnit,
  formatDecimalInput,
  getTaxTypeMeta,
  normalizeDecimalString,
  normalizeRateString,
  parseCopInputToCents,
  parseDecimalToMilli,
  parseRateToBps,
  type TaxType,
  taxTypeAllowsIncludesTax,
} from '@/lib/money'
import {
  computeLine,
  type LineAmounts,
  type LineResult,
  MAX_MONEY_CENTS,
  type PurchaseTotals,
  sumLines,
} from '@/lib/purchase-math'

export type CreatePurchaseBody =
  components['schemas']['CreatePurchaseInputBody']
type CreatedPurchase = components['schemas']['PurchaseDetailBody']
type LookupResult = components['schemas']['LookupResultBody']
type CatalogProduct = components['schemas']['ProductDetailBody']

export const MAX_LINES = 200

export type DraftLine = {
  key: string
  productId: string
  productName: string
  baseUnit: BaseUnit
  requiresLot: boolean
  presentationId: string
  presentationName: string
  conversionFactor: string
  /** As typed, with a comma for decimals. */
  quantity: string
  /** As typed, in pesos per presentation. */
  cost: string
  taxType: TaxType
  taxRate: string
  /** Null follows the draft-wide choice. */
  includesTax: boolean | null
  lotCode: string
  expiresOn: string
}

export type PurchaseDraft = {
  /** Client-generated, so retries never post the purchase twice. */
  id: string
  supplierId: string
  supplierName: string
  invoiceNumber: string
  purchasedOn: string
  costsIncludeTax: boolean
  /** A submission ended without an answer and may have posted. */
  unconfirmed: boolean
  lines: DraftLine[]
}

export function emptyDraft(today: string): PurchaseDraft {
  return {
    id: crypto.randomUUID(),
    supplierId: '',
    supplierName: '',
    invoiceNumber: '',
    purchasedOn: today,
    costsIncludeTax: false,
    unconfirmed: false,
    lines: [],
  }
}

type LookupFields = Pick<
  LookupResult,
  | 'product_id'
  | 'product_name'
  | 'base_unit'
  | 'requires_lot'
  | 'presentation_id'
  | 'presentation_name'
  | 'conversion_factor'
  | 'tax_type'
  | 'tax_rate'
>

/** A line for a presentation found by search or scan. */
export function lineFromLookup(
  found: LookupFields,
  quantity = '',
): DraftLine {
  return {
    key: crypto.randomUUID(),
    productId: found.product_id,
    productName: found.product_name,
    baseUnit: found.base_unit,
    requiresLot: found.requires_lot,
    presentationId: found.presentation_id,
    presentationName: found.presentation_name,
    conversionFactor: found.conversion_factor,
    quantity,
    cost: '',
    taxType: found.tax_type,
    taxRate: formatDecimalInput(found.tax_rate),
    includesTax: null,
    lotCode: '',
    expiresOn: '',
  }
}

export type ProductLinkPlan = 'unconfirmed' | 'duplicate' | 'full' | 'append'

/** What `/compras/nueva?producto=` may do to the draft. */
export function planProductLink(
  draft: PurchaseDraft,
  productId: string,
): ProductLinkPlan {
  if (draft.unconfirmed) return 'unconfirmed'
  if (draft.lines.some((l) => l.productId === productId)) return 'duplicate'
  return draft.lines.length >= MAX_LINES ? 'full' : 'append'
}

/** Why `lineFromProduct` returned nothing. */
export function purchaseRefusal(
  product: Pick<CatalogProduct, 'name' | 'is_active'>,
): string {
  return product.is_active
    ? `${product.name} no tiene una presentación activa para comprar.`
    : `${product.name} está inactivo y no se puede incluir en una compra.`
}

/**
 * A line for a product's largest active presentation, or null when nothing of
 * it can be bought.
 */
export function lineFromProduct(product: CatalogProduct): DraftLine | null {
  if (!product.is_active) return null
  let largest: CatalogProduct['presentations'][number] | null = null
  let largestMilli = 0n
  for (const presentation of product.presentations) {
    const milli = parseDecimalToMilli(presentation.conversion_factor) ?? 0n
    if (presentation.is_active && milli > largestMilli) {
      largest = presentation
      largestMilli = milli
    }
  }
  if (!largest) return null
  return lineFromLookup({
    product_id: product.id,
    product_name: product.name,
    base_unit: product.base_unit,
    requires_lot: product.requires_lot,
    presentation_id: largest.id,
    presentation_name: largest.name,
    conversion_factor: largest.conversion_factor,
    tax_type: largest.tax_type,
    tax_rate: largest.tax_rate,
  })
}

/** The typed quantity plus one; a missing or unreadable one becomes 1. */
export function incrementQuantity(raw: string): string {
  const milli = (quantityMilli(raw) ?? 0n) + 1_000n
  const fraction = (milli % 1_000n).toString().padStart(3, '0')
  return formatDecimalInput(`${milli / 1_000n}.${fraction}`)
}

/** The scan that can still be taken back as a box of another lot. */
export type LotSplit = { lineKey: string; previousQuantity: string }

/**
 * Takes the unit the last scan added out of a line and puts it on a new line
 * right below, with its lot still to be typed. Null when the line is gone.
 */
export function splitLotLine(
  lines: readonly DraftLine[],
  split: LotSplit,
): { lines: DraftLine[]; added: DraftLine } | null {
  const at = lines.findIndex((l) => l.key === split.lineKey)
  if (at < 0) return null
  const original = lines[at]
  const added: DraftLine = {
    ...original,
    key: crypto.randomUUID(),
    quantity: '1',
    lotCode: '',
    expiresOn: '',
  }
  // A line without a quantity before the scan goes back to none, never to 0.
  const previous =
    quantityMilli(split.previousQuantity) === 0n ? '' : split.previousQuantity
  return {
    lines: [
      ...lines.slice(0, at),
      { ...original, quantity: previous },
      added,
      ...lines.slice(at + 1),
    ],
    added,
  }
}

export function hasUnsavedData(draft: PurchaseDraft): boolean {
  return Boolean(
    draft.unconfirmed ||
      draft.lines.length ||
      draft.supplierId ||
      draft.invoiceNumber.trim(),
  )
}

/**
 * Updates the lines whose presentation now holds a different number of base
 * units, and names their products. The quantities typed against the old factor
 * must be reviewed before posting.
 */
export function syncConversionFactors(
  draft: PurchaseDraft,
  products: ReadonlyMap<string, CatalogProduct>,
): { draft: PurchaseDraft; changed: string[] } {
  const changed = new Set<string>()
  const lines = draft.lines.map((line) => {
    const current = products
      .get(line.productId)
      ?.presentations?.find((p) => p.id === line.presentationId)
    if (
      !current ||
      parseDecimalToMilli(current.conversion_factor) ===
        parseDecimalToMilli(line.conversionFactor)
    ) {
      return line
    }
    changed.add(line.productName)
    return {
      ...line,
      presentationName: current.name,
      conversionFactor: current.conversion_factor,
    }
  })
  return changed.size
    ? { draft: { ...draft, lines }, changed: [...changed] }
    : { draft, changed: [] }
}

export type PurchaseLookup<T> =
  | { kind: 'found'; purchase: T }
  | { kind: 'absent' }
  | { kind: 'unreachable'; error: unknown }

/** Finds out whether an unconfirmed submission posted. Only a 404 says no. */
export async function lookUpSubmission<T>(
  get: () => Promise<T>,
): Promise<PurchaseLookup<T>> {
  try {
    return { kind: 'found', purchase: await get() }
  } catch (error) {
    return (error as { statusCode?: number } | null)?.statusCode === 404
      ? { kind: 'absent' }
      : { kind: 'unreachable', error }
  }
}

export function lineIncludesTax(
  line: Pick<DraftLine, 'taxType' | 'includesTax'>,
  costsIncludeTax: boolean,
): boolean {
  return (
    taxTypeAllowsIncludesTax(line.taxType) &&
    (line.includesTax ?? costsIncludeTax)
  )
}

/** Whether a line reads its cost differently from the draft-wide choice. */
export function isTaxOverride(
  line: Pick<DraftLine, 'taxType' | 'includesTax'>,
  costsIncludeTax: boolean,
): boolean {
  return (
    taxTypeAllowsIncludesTax(line.taxType) &&
    line.includesTax !== null &&
    line.includesTax !== costsIncludeTax
  )
}

export function lineRate(line: Pick<DraftLine, 'taxType' | 'taxRate'>): string {
  return getTaxTypeMeta(line.taxType).fixedRate ?? line.taxRate
}

export function quantityMilli(raw: string): bigint | null {
  const normalized = normalizeDecimalString(raw)
  return normalized === null ? null : parseDecimalToMilli(normalized)
}

/** Null while the quantity or the cost is missing or unreadable. */
export function computeDraftLine(
  line: DraftLine,
  costsIncludeTax: boolean,
): LineResult | null {
  const qtyMilli = quantityMilli(line.quantity)
  const cost = parseCopInputToCents(line.cost)
  const factorMilli = parseDecimalToMilli(line.conversionFactor)
  const rateBps = parseRateToBps(lineRate(line))
  if (
    qtyMilli === null ||
    qtyMilli <= 0n ||
    cost === null ||
    factorMilli === null ||
    rateBps === null
  ) {
    return null
  }
  return computeLine({
    qtyMilli,
    factorMilli,
    unitCostCents: BigInt(cost),
    rateBps,
    includesTax: lineIncludesTax(line, costsIncludeTax),
  })
}

export function draftTotals(draft: PurchaseDraft): PurchaseTotals {
  const computed: Array<{ taxType: TaxType } & LineAmounts> = []
  for (const line of draft.lines) {
    const result = computeDraftLine(line, draft.costsIncludeTax)
    if (result?.ok) computed.push({ ...result, taxType: line.taxType })
  }
  return sumLines(computed)
}

/** How a line's tax reads. "excluido" and a 0% "exento" are never merged. */
export function taxLabel(taxType: TaxType, taxRate: string): string {
  if (taxType === 'excluido') return 'Excluido'
  if (taxType === 'exento') return '0%'
  const rate = formatDecimalInput(taxRate)
  return taxType === 'inc' ? `INC ${rate}%` : `${rate}%`
}

/** taxLabel where no "IVA" heading is in sight. */
export function taxTag(taxType: TaxType, taxRate: string): string {
  const label = taxLabel(taxType, taxRate)
  return taxType === 'excluido' || taxType === 'inc' ? label : `IVA ${label}`
}

const LOT_CODE_RE = /^[A-Z0-9]([A-Z0-9 ./_-]{0,38}[A-Z0-9])?$/

/** Like inventory.NormalizeLotCode. Null when the code is not valid. */
export function normalizeLotCode(raw: string): string | null {
  const code = raw.normalize('NFC').trim().replace(/\s+/g, ' ').toUpperCase()
  return LOT_CODE_RE.test(code) ? code : null
}

/** The form the API stores: without dots or spaces. */
export function normalizeNit(raw: string): string {
  return raw.replace(/[.\s]/g, '')
}

/** "900418732-3" as "900.418.732-3". Other shapes are left as written. */
export function formatNit(nit: string): string {
  const match = /^(\d+)(-\d)?$/.exec(normalizeNit(nit))
  if (!match) return nit
  return `${addThousandsSeparators(match[1])}${match[2] ?? ''}`
}

const NIT_WEIGHTS = [3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71]

/**
 * Whether the DIAN mod-11 check digit contradicts the number. A NIT written
 * without a check digit is not judged.
 */
export function hasWrongCheckDigit(raw: string): boolean {
  const match = /^(\d{1,15})-(\d)$/.exec(normalizeNit(raw))
  if (!match) return false
  const sum = [...match[1]]
    .reverse()
    .reduce((acc, digit, i) => acc + Number(digit) * NIT_WEIGHTS[i], 0)
  const rest = sum % 11
  return Number(match[2]) !== (rest > 1 ? 11 - rest : rest)
}

export type LineField =
  | 'presentation'
  | 'quantity'
  | 'cost'
  | 'tax'
  | 'lotCode'
  | 'expiresOn'

export type HeaderField = 'supplier' | 'invoice' | 'date' | 'lines'

export type DraftErrors = {
  header: Partial<Record<HeaderField, string>>
  lines: Record<string, Partial<Record<LineField, string>>>
}

export const NO_ERRORS: DraftErrors = { header: {}, lines: {} }

export function hasErrors(errors: DraftErrors): boolean {
  return (
    Object.keys(errors.header).length > 0 ||
    Object.keys(errors.lines).length > 0
  )
}

export function validateDraft(
  draft: PurchaseDraft,
  today: string,
): DraftErrors {
  const errors: DraftErrors = { header: {}, lines: {} }
  if (!draft.supplierId) errors.header.supplier = 'Elige un proveedor.'
  if (!draft.purchasedOn) {
    errors.header.date = 'Elige la fecha de la compra.'
  } else if (draft.purchasedOn > today) {
    errors.header.date = 'La fecha no puede ser futura.'
  }
  if (draft.lines.length === 0) {
    errors.header.lines = 'Agrega al menos un producto.'
  } else if (draft.lines.length > MAX_LINES) {
    errors.header.lines = `Una compra admite máximo ${MAX_LINES} líneas.`
  }

  const expiryByLot = new Map<string, string>()
  for (const line of draft.lines) {
    const found: Partial<Record<LineField, string>> = {}
    const qty = quantityMilli(line.quantity)
    if (qty === null || qty <= 0n) {
      found.quantity = 'Escribe una cantidad mayor a 0, sin puntos de miles.'
    }
    if (!line.cost.trim()) {
      found.cost = 'Escribe el costo. Si fue gratis, pon 0.'
    } else if (parseCopInputToCents(line.cost) === null) {
      found.cost = 'Escribe un costo válido en pesos.'
    }
    if (line.taxType === 'inc') {
      const bps = parseRateToBps(line.taxRate)
      if (!bps) found.tax = 'Escribe una tarifa INC mayor a 0%.'
    }
    const result = computeDraftLine(line, draft.costsIncludeTax)
    if (result && 'error' in result) {
      found.quantity =
        result.error === 'indivisible'
          ? 'Esa cantidad no da unidades exactas en esta presentación.'
          : 'El valor de esta línea es demasiado grande.'
    }
    if (line.requiresLot) {
      const code = normalizeLotCode(line.lotCode)
      if (!line.lotCode.trim()) {
        found.lotCode = 'Escribe el lote.'
      } else if (!code) {
        found.lotCode = 'Usa letras, números y . / _ - (máximo 40).'
      }
      if (!line.expiresOn) {
        found.expiresOn = 'Escribe cuándo vence.'
      } else if (line.expiresOn < today) {
        found.expiresOn = 'Ese lote ya venció y no se puede recibir.'
      } else if (line.expiresOn > '2100-12-31') {
        found.expiresOn = 'Revisa el año de vencimiento.'
      } else if (code) {
        const lot = `${line.productId}|${code}`
        const seen = expiryByLot.get(lot)
        if (seen && seen !== line.expiresOn) {
          found.expiresOn = `El lote ${code} tiene otro vencimiento en otra línea.`
        }
        expiryByLot.set(lot, seen ?? line.expiresOn)
      }
    }
    if (Object.keys(found).length > 0) errors.lines[line.key] = found
  }

  if (
    !hasErrors(errors) &&
    draftTotals(draft).totalCents > MAX_MONEY_CENTS
  ) {
    errors.header.lines = 'El total de la compra es demasiado grande.'
  }
  return errors
}

/** Only call it for a draft that passed validateDraft. */
export function buildPurchaseBody(draft: PurchaseDraft): CreatePurchaseBody {
  const invoice = draft.invoiceNumber.trim()
  return {
    id: draft.id,
    supplier_id: draft.supplierId,
    purchased_on: draft.purchasedOn,
    ...(invoice ? { supplier_invoice_number: invoice } : {}),
    items: draft.lines.map((line) => ({
      presentation_id: line.presentationId,
      quantity: normalizeDecimalString(line.quantity) ?? '',
      unit_cost_cents: parseCopInputToCents(line.cost) ?? 0,
      cost_includes_tax: lineIncludesTax(line, draft.costsIncludeTax),
      tax_type: line.taxType,
      ...(line.taxType === 'inc'
        ? { tax_rate: normalizeRateString(line.taxRate) ?? '' }
        : {}),
      ...(line.requiresLot
        ? {
            lot_code: normalizeLotCode(line.lotCode) ?? '',
            expires_on: line.expiresOn,
          }
        : {}),
    })),
  }
}

/**
 * Whether a posted purchase is exactly what the draft would post. Tells a
 * repeated submission apart from a draft edited after it was posted.
 */
export function matchesPurchase(
  draft: PurchaseDraft,
  purchase: CreatedPurchase,
): boolean {
  const body = buildPurchaseBody(draft)
  return (
    body.supplier_id === purchase.supplier_id &&
    (body.supplier_invoice_number ?? '') ===
      (purchase.supplier_invoice_number ?? '') &&
    body.purchased_on === purchase.purchased_on &&
    body.items.length === purchase.items.length &&
    body.items.every((line, i) => {
      const posted = purchase.items[i]
      return (
        line.presentation_id === posted.presentation_id &&
        parseDecimalToMilli(draft.lines[i].conversionFactor) ===
          parseDecimalToMilli(posted.conversion_factor) &&
        parseDecimalToMilli(line.quantity) ===
          parseDecimalToMilli(posted.quantity) &&
        line.unit_cost_cents === posted.unit_cost_cents &&
        line.tax_type === posted.tax_type &&
        parseRateToBps(lineRate(draft.lines[i])) ===
          parseRateToBps(posted.tax_rate) &&
        line.cost_includes_tax === posted.cost_includes_tax &&
        (line.lot_code ?? null) === posted.lot_code &&
        (line.expires_on ?? null) === posted.expires_on
      )
    })
  )
}

const STORAGE_PREFIX = 'kipu:purchase-draft:'

export function draftStorageKey(tenantId: string, userId: string): string {
  return `${STORAGE_PREFIX}${tenantId}:${userId}`
}

export function loadDraft(key: string): PurchaseDraft | null {
  try {
    const parsed = JSON.parse(
      sessionStorage.getItem(key) ?? 'null',
    ) as PurchaseDraft | null
    return parsed && typeof parsed.id === 'string' && Array.isArray(parsed.lines)
      ? parsed
      : null
  } catch {
    return null
  }
}

export function saveDraft(key: string, draft: PurchaseDraft): void {
  try {
    sessionStorage.setItem(key, JSON.stringify(draft))
  } catch {
    // Storage can be unavailable; the form still works without it.
  }
}

export function removeDraft(key: string): void {
  try {
    sessionStorage.removeItem(key)
  } catch {
    // Nothing to clear without storage.
  }
}

export function clearAllDrafts(): void {
  try {
    for (const key of Object.keys(sessionStorage)) {
      if (key.startsWith(STORAGE_PREFIX)) sessionStorage.removeItem(key)
    }
  } catch {
    // Nothing to clear without storage.
  }
}
