import type { components } from '@/api/schema'

export type TaxType = components['schemas']['PresentationBody']['tax_type']
export type BaseUnit = components['schemas']['ProductBody']['base_unit']

export const BASE_UNIT_OPTIONS: ReadonlyArray<{
  value: BaseUnit
  label: string
  shortLabel: string
}> = [
  { value: 'unit', label: 'Unidad (und)', shortLabel: 'und' },
  { value: 'kg', label: 'Kilogramo (kg)', shortLabel: 'kg' },
  { value: 'g', label: 'Gramo (g)', shortLabel: 'g' },
  { value: 'l', label: 'Litro (L)', shortLabel: 'L' },
  { value: 'ml', label: 'Mililitro (mL)', shortLabel: 'mL' },
  { value: 'm', label: 'Metro (m)', shortLabel: 'm' },
]

export function getBaseUnitShortLabel(unit: BaseUnit): string {
  return BASE_UNIT_OPTIONS.find((item) => item.value === unit)?.shortLabel ?? unit
}

export const TAX_TYPE_OPTIONS: ReadonlyArray<{
  value: TaxType
  label: string
  shortLabel: string
  fixedRate: string | null
  allowsIncludesTax: boolean
}> = [
  {
    value: 'excluido',
    label: 'Excluido (0%)',
    shortLabel: 'Excluido',
    fixedRate: '0.00',
    allowsIncludesTax: false,
  },
  {
    value: 'exento',
    label: 'Exento (0%)',
    shortLabel: 'Exento',
    fixedRate: '0.00',
    allowsIncludesTax: false,
  },
  {
    value: 'iva_5',
    label: 'IVA 5%',
    shortLabel: 'IVA 5%',
    fixedRate: '5.00',
    allowsIncludesTax: true,
  },
  {
    value: 'iva_19',
    label: 'IVA 19%',
    shortLabel: 'IVA 19%',
    fixedRate: '19.00',
    allowsIncludesTax: true,
  },
  {
    value: 'inc',
    label: 'Impoconsumo (INC)',
    shortLabel: 'INC',
    fixedRate: null,
    allowsIncludesTax: true,
  },
]

export function getTaxTypeMeta(taxType: TaxType) {
  return (
    TAX_TYPE_OPTIONS.find((item) => item.value === taxType) ?? TAX_TYPE_OPTIONS[0]
  )
}

export function defaultTaxRateForType(taxType: TaxType): string {
  const meta = getTaxTypeMeta(taxType)
  return meta.fixedRate ?? '8.00'
}

export function taxTypeAllowsIncludesTax(taxType: TaxType): boolean {
  return getTaxTypeMeta(taxType).allowsIncludesTax
}

const RATE_SCALE = 10_000n
const QTY_SCALE = 1_000n
// Cap unit retail prices at $999.999.999,99 COP so accidental 13-digit EAN barcode scans
// in price fields are always rejected cleanly.
const MAX_COP_CENTS = 99_999_999_999n

/**
 * Exact symmetric half-up rounding for (a * b) / denom using BigInt,
 * matching mulDivHalfUp in backend/internal/pos/pricing.go.
 */
export function mulDivHalfUp(a: bigint, b: bigint, denom: bigint): bigint {
  let num = a * b
  const negative = num < 0n
  if (negative) num = -num
  const rounded = (num * 2n + denom) / (denom * 2n)
  return negative ? -rounded : rounded
}

/**
 * Parses a decimal rate string (e.g. "19", "19.00", "8,5") into basis points
 * (1900 = 19.00%) without floating-point arithmetic.
 */
export function parseRateToBps(raw: string): bigint | null {
  const cleaned = raw.trim().replace(',', '.')
  if (!/^\d{1,3}(\.\d{1,2})?$/.test(cleaned)) return null
  const [intPart, fracPart = ''] = cleaned.split('.')
  const paddedFrac = fracPart.padEnd(2, '0')
  const bps = BigInt(intPart) * 100n + BigInt(paddedFrac)
  if (bps < 0n || bps > RATE_SCALE) return null
  return bps
}

/**
 * Normalizes a rate string to 2-decimal backend format (e.g. "8" -> "8.00").
 */
export function normalizeRateString(raw: string): string | null {
  const bps = parseRateToBps(raw)
  if (bps === null) return null
  const whole = bps / 100n
  const frac = (bps % 100n).toString().padStart(2, '0')
  return `${whole.toString()}.${frac}`
}

/**
 * Parses a canonical backend decimal string (up to 3 decimals, dot separator)
 * into milli-units (1000 = 1.000) without floating-point arithmetic.
 */
export function parseDecimalToMilli(raw: string): bigint | null {
  const cleaned = raw.trim().replace(',', '.')
  if (!/^\d{1,11}(\.\d{1,3})?$/.test(cleaned)) return null
  const [intPart, fracPart = ''] = cleaned.split('.')
  const paddedFrac = fracPart.padEnd(3, '0')
  return BigInt(intPart) * QTY_SCALE + BigInt(paddedFrac)
}

/**
 * Normalizes a user-typed decimal (factor or min_stock) for backend fields
 * matching ^[0-9]{1,11}(\.[0-9]{1,3})?$.
 * Rejects ambiguous es-CO thousands-dot patterns like "1.000" or "2.500" so
 * "1.000" is never silently saved as 1 instead of 1000.
 */
export function normalizeDecimalString(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  // Reject Colombian thousands-grouped dot patterns (e.g. 1.000, 12.500)
  if (/^\d{1,3}(\.\d{3})+$/.test(trimmed)) return null

  const cleaned = trimmed.replace(',', '.')
  if (!/^\d{1,11}(\.\d{1,3})?$/.test(cleaned)) return null
  const [intPart, fracPart] = cleaned.split('.')
  const normalizedInt = BigInt(intPart).toString()
  return fracPart !== undefined ? `${normalizedInt}.${fracPart}` : normalizedInt
}

/**
 * Formats a backend 3-decimal string into a plain editable es-CO decimal string
 * using comma for decimals and no thousands dots (e.g. "1000.000" -> "1000", "0.500" -> "0,5").
 */
export function formatDecimalInput(raw: string): string {
  const milli = parseDecimalToMilli(raw)
  if (milli === null) return raw
  const whole = milli / QTY_SCALE
  const frac = Number(milli % QTY_SCALE)
  if (frac === 0) return whole.toString()
  const trimmedFrac = frac.toString().padStart(3, '0').replace(/0+$/, '')
  return `${whole.toString()},${trimmedFrac}`
}

/**
 * Formats a backend 3-decimal factor string for Spanish display (e.g. "100.000" -> "100", "0.500" -> "0,5").
 */
export function formatFactor(raw: string): string {
  const milli = parseDecimalToMilli(raw)
  if (milli === null) return raw
  const whole = milli / QTY_SCALE
  const frac = Number(milli % QTY_SCALE)
  const formattedWhole = addThousandsSeparators(whole)
  if (frac === 0) return formattedWhole
  const trimmedFrac = frac.toString().padStart(3, '0').replace(/0+$/, '')
  return `${formattedWhole},${trimmedFrac}`
}

export function addThousandsSeparators(whole: bigint | string): string {
  const str = whole.toString()
  let out = ''
  for (let i = 0; i < str.length; i += 1) {
    if (i > 0 && (str.length - i) % 3 === 0) out += '.'
    out += str[i]
  }
  return out
}

/**
 * Formats minor units (cents, where 100 cents = $1 COP) into "$ 12.500".
 * Displays decimals only when cents % 100 !== 0.
 */
export function formatCop(cents: number): string {
  if (!Number.isSafeInteger(cents)) return '$ 0'
  return formatCopBigInt(BigInt(cents))
}

/** Like formatCop, for amounts computed in BigInt that may exceed a safe number. */
export function formatCopBigInt(cents: bigint): string {
  const negative = cents < 0n
  const abs = negative ? -cents : cents
  const pesos = abs / 100n
  const rem = Number(abs % 100n)
  const body =
    rem === 0
      ? addThousandsSeparators(pesos)
      : `${addThousandsSeparators(pesos)},${rem.toString().padStart(2, '0')}`
  return `${negative ? '-' : ''}$ ${body}`
}

/**
 * Formats minor units into a plain editable COP peso string without "$ " (e.g. "12.500").
 */
export function formatCopInput(cents: number): string {
  if (!Number.isSafeInteger(cents) || cents < 0) return ''
  const big = BigInt(cents)
  const pesos = big / 100n
  const rem = Number(big % 100n)
  if (rem === 0) return addThousandsSeparators(pesos)
  return `${addThousandsSeparators(pesos)},${rem.toString().padStart(2, '0')}`
}

/**
 * Parses a user-entered COP price string (e.g. "12.500", "$ 12500", "12.500,50")
 * into exact integer minor units (cents). Never uses floats.
 * Dots are accepted ONLY as valid thousands separators (groups of 3 digits),
 * so "12500.50" or "12.50" is rejected instead of being multiplied by 100.
 * Anything else is rejected rather than cleaned up: one leading "$", no inner
 * spaces, no sign, and no invisible format characters.
 */
export function parseCopInputToCents(raw: string): number | null {
  const total = parseCopInput(raw)
  return total === null || total > MAX_COP_CENTS ? null : Number(total)
}

/** parseCopInputToCents without the price limit, for amounts with their own. */
export function parseCopInput(raw: string): bigint | null {
  if (/\p{Cf}/u.test(raw)) return null
  const trimmed = raw.trim().replace(/^\$\s*/, '')

  const parts = trimmed.split(',')
  if (parts.length > 2) return null

  const intPart = parts[0]
  if (!/^(\d+|[1-9]\d{0,2}(\.\d{3})+)$/.test(intPart)) return null
  const intDigits = intPart.replace(/\./g, '')

  let fracCents = 0n
  if (parts.length === 2) {
    if (!/^\d{1,2}$/.test(parts[1])) return null
    fracCents = BigInt(parts[1].padEnd(2, '0'))
  }

  return BigInt(intDigits) * 100n + fracCents
}

export interface TaxBreakdown {
  baseCents: number
  taxCents: number
  totalCents: number
  effectiveRateBps: number
}

/**
 * Computes exact Colombian DIAN tax breakdown matching backend/internal/pos/pricing.go.
 */
export function calculateTaxBreakdown(
  salePriceCents: number,
  taxType: TaxType,
  taxRateStr: string,
  priceIncludesTax: boolean,
): TaxBreakdown | null {
  if (!Number.isSafeInteger(salePriceCents) || salePriceCents < 0) return null

  const meta = getTaxTypeMeta(taxType)
  const effectiveRateStr = meta.fixedRate ?? taxRateStr
  const rateBps = parseRateToBps(effectiveRateStr)
  if (rateBps === null) return null

  const amount = BigInt(salePriceCents)
  if (rateBps === 0n) {
    return {
      baseCents: salePriceCents,
      taxCents: 0,
      totalCents: salePriceCents,
      effectiveRateBps: 0,
    }
  }

  if (priceIncludesTax) {
    const base = mulDivHalfUp(amount, RATE_SCALE, RATE_SCALE + rateBps)
    const tax = amount - base
    return {
      baseCents: Number(base),
      taxCents: Number(tax),
      totalCents: salePriceCents,
      effectiveRateBps: Number(rateBps),
    }
  }

  const tax = mulDivHalfUp(amount, rateBps, RATE_SCALE)
  const total = amount + tax
  if (total > BigInt(Number.MAX_SAFE_INTEGER)) return null
  return {
    baseCents: salePriceCents,
    taxCents: Number(tax),
    totalCents: Number(total),
    effectiveRateBps: Number(rateBps),
  }
}

/**
 * Computes price per single base unit in cents using BigInt half-up rounding.
 */
export function computeUnitPriceCents(
  salePriceCents: number,
  conversionFactorStr: string,
): number | null {
  if (!Number.isSafeInteger(salePriceCents) || salePriceCents < 0) return null
  const factorMilli = parseDecimalToMilli(conversionFactorStr)
  if (factorMilli === null || factorMilli <= 0n) return null
  const unitCents = mulDivHalfUp(BigInt(salePriceCents), QTY_SCALE, factorMilli)
  if (unitCents > BigInt(Number.MAX_SAFE_INTEGER)) return null
  return Number(unitCents)
}

/**
 * Computes ratio between two consecutive presentation conversion factors
 * (e.g. Caja 100 / Blister 10 -> "10") for the Quipu cord knot labels.
 */
export function computeFactorStepRatio(
  parentFactorStr: string,
  childFactorStr: string,
): string {
  const parent = parseDecimalToMilli(parentFactorStr)
  const child = parseDecimalToMilli(childFactorStr)
  if (!parent || !child || child <= 0n) return '×'
  const ratioMilli = mulDivHalfUp(parent, QTY_SCALE, child)
  const whole = ratioMilli / QTY_SCALE
  const frac = Number(ratioMilli % QTY_SCALE)
  if (frac === 0) return whole.toString()
  const trimmedFrac = frac.toString().padStart(3, '0').replace(/0+$/, '')
  return `${whole.toString()},${trimmedFrac}`
}
