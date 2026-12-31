import { addDays, formatShortDate } from '@/lib/dates'
import type { BaseUnit } from '@/lib/money'
import type {
  KardexMovement,
  KardexMovementType,
} from '@/providers/inventory-provider'

export type MovementDirection = 'in' | 'out' | 'loss' | 'cost'

export type MovementTypeMeta = {
  value: KardexMovementType
  label: string
  /** Shorter label used inside table rows when the column already shows direction. */
  rowLabel?: string
  dir: MovementDirection
  noneLabel: string
  filterHint?: string
}

export const MOVEMENT_TYPES: Record<KardexMovementType, MovementTypeMeta> = {
  initial_stock: {
    value: 'initial_stock',
    label: 'Inventario inicial',
    dir: 'in',
    noneLabel: 'inventario inicial',
  },
  purchase_in: {
    value: 'purchase_in',
    label: 'Compra',
    dir: 'in',
    noneLabel: 'compras',
  },
  return_in: {
    value: 'return_in',
    label: 'Devolución de cliente',
    dir: 'in',
    noneLabel: 'devoluciones de clientes',
  },
  adjustment_in: {
    value: 'adjustment_in',
    label: 'Ajuste de entrada',
    rowLabel: 'Ajuste',
    dir: 'in',
    noneLabel: 'ajustes de entrada',
  },
  sale_out: {
    value: 'sale_out',
    label: 'Venta',
    dir: 'out',
    noneLabel: 'ventas',
  },
  adjustment_out: {
    value: 'adjustment_out',
    label: 'Ajuste de salida',
    rowLabel: 'Ajuste',
    dir: 'out',
    noneLabel: 'ajustes de salida',
  },
  writeoff: {
    value: 'writeoff',
    label: 'Baja',
    dir: 'loss',
    noneLabel: 'bajas',
    filterHint: 'daño, vencido, pérdida',
  },
  cost_adjustment: {
    value: 'cost_adjustment',
    label: 'Corrección de costo',
    dir: 'cost',
    noneLabel: 'correcciones de costo',
  },
  purchase_reversal: {
    value: 'purchase_reversal',
    label: 'Reversa de compra',
    dir: 'out',
    noneLabel: 'reversas de compra',
  },
}

export const REASON_LABELS: Record<
  NonNullable<KardexMovement['reason_code']>,
  string
> = {
  shrinkage: 'Merma',
  damage: 'Daño',
  theft: 'Robo',
  expired: 'Vencido',
  count_error: 'Error de conteo',
  other: 'Otro',
}

export const INBOUND_TYPES: ReadonlyArray<MovementTypeMeta> = [
  MOVEMENT_TYPES.initial_stock,
  MOVEMENT_TYPES.purchase_in,
  MOVEMENT_TYPES.return_in,
  MOVEMENT_TYPES.adjustment_in,
]

export const OUTBOUND_TYPES: ReadonlyArray<MovementTypeMeta> = [
  MOVEMENT_TYPES.sale_out,
  MOVEMENT_TYPES.adjustment_out,
  MOVEMENT_TYPES.writeoff,
  MOVEMENT_TYPES.purchase_reversal,
]

export const COST_TYPES: ReadonlyArray<MovementTypeMeta> = [
  MOVEMENT_TYPES.cost_adjustment,
]

const ALL_MOVEMENT_TYPE_VALUES = new Set<string>(Object.keys(MOVEMENT_TYPES))

const ISO_DATE_RE = /^(\d{4})-(\d{2})-(\d{2})$/
const UUID_RE =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/**
 * Validates a YYYY-MM-DD calendar date (including real month/day bounds like
 * rejecting 2026-02-30 or 2026-13-45). Returns "" when invalid.
 */
export function parseValidCalendarDate(raw: string | null | undefined): string {
  if (!raw) return ''
  const match = ISO_DATE_RE.exec(raw.trim())
  if (!match) return ''
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  if (year < 2000 || year > 2100 || month < 1 || month > 12 || day < 1 || day > 31) {
    return ''
  }
  const d = new Date(Date.UTC(year, month - 1, day))
  if (
    d.getUTCFullYear() !== year ||
    d.getUTCMonth() + 1 !== month ||
    d.getUTCDate() !== day
  ) {
    return ''
  }
  return raw.trim()
}

export function isValidUuid(raw: string | null | undefined): boolean {
  return Boolean(raw && UUID_RE.test(raw.trim()))
}

export function isMovementType(v: string): v is KardexMovementType {
  return ALL_MOVEMENT_TYPE_VALUES.has(v)
}

const BASE_UNIT_LONG_LABELS: Record<BaseUnit, string> = {
  unit: 'unidades',
  kg: 'kg',
  g: 'g',
  l: 'L',
  ml: 'mL',
  m: 'm',
}

export function getBaseUnitLongLabel(unit: BaseUnit): string {
  return BASE_UNIT_LONG_LABELS[unit]
}

export function groupThousands(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+$)/g, '.')
}

/** Counts significant decimal places in a decimal string (e.g. "12.500" -> 1). */
export function significantDecimals(raw: string): number {
  const frac = raw.split('.')[1] ?? ''
  return frac.replace(/0+$/, '').length
}

/**
 * Formats a 3-decimal quantity string without floats. Returns visible sign,
 * unsigned digits, and an invisible trailing decimal pad so stacked numbers
 * share a decimal axis.
 */
export function formatQuantityParts(
  raw: string,
  options: { places?: number; sign?: boolean } = {},
): { sign: string; value: string; text: string; pad: string } {
  const { places = 0, sign = false } = options
  const neg = raw.startsWith('-')
  const unsigned = neg ? raw.slice(1) : raw
  const [intPart = '0', fracPart = ''] = unsigned.split('.')
  const dec = fracPart.replace(/0+$/, '')
  const milli = BigInt(intPart) * 1000n + BigInt(fracPart.padEnd(3, '0').slice(0, 3))
  const prefix = neg ? '\u2212' : sign && milli > 0n ? '+' : ''
  const value = `${groupThousands(intPart)}${dec ? `,${dec}` : ''}`
  const pad =
    places > dec.length
      ? `${dec ? '' : ','}${'0'.repeat(places - dec.length)}`
      : ''
  return { sign: prefix, value, text: `${prefix}${value}`, pad }
}

/** Parses a signed 3-decimal quantity string into exact thousandths (BigInt). */
export function parseQtyToMilli(raw: string): bigint {
  const trimmed = raw.trim()
  const neg = trimmed.startsWith('-')
  const unsigned = neg ? trimmed.slice(1) : trimmed
  const [intPart = '0', fracPart = ''] = unsigned.split('.')
  const padded = fracPart.padEnd(3, '0').slice(0, 3)
  const val = BigInt(intPart) * 1000n + BigInt(padded)
  return neg ? -val : val
}

export function milliToQtyString(milli: bigint): string {
  const neg = milli < 0n
  const abs = neg ? -milli : milli
  const whole = abs / 1000n
  const frac = abs % 1000n
  return `${neg ? '-' : ''}${whole}.${String(frac).padStart(3, '0')}`
}

export function sumQtyStrings(values: ReadonlyArray<string>): string {
  let acc = 0n
  for (const v of values) {
    acc += parseQtyToMilli(v)
  }
  return milliToQtyString(acc)
}

export function isMultiUnitFactor(conversionFactor: string): boolean {
  return parseQtyToMilli(conversionFactor) > 1000n
}

/**
 * Formats a 6-decimal unit-cost peso string (e.g. "86.940000") into COP whole
 * pesos + 2-decimal centavos using exact half-up BigInt rounding.
 */
export function formatUnitCostParts(raw: string): {
  whole: string
  cents: string
} {
  const trimmed = raw.trim()
  const neg = trimmed.startsWith('-')
  const unsigned = neg ? trimmed.slice(1) : trimmed
  const [intPart = '0', fracPart = ''] = unsigned.split('.')
  const micros =
    BigInt(intPart) * 1_000_000n + BigInt(fracPart.padEnd(6, '0').slice(0, 6))
  const centsTotal = (micros + 5000n) / 10_000n
  const wholePesos = centsTotal / 100n
  const remCents = centsTotal % 100n
  return {
    whole: `${neg ? '\u2212' : ''}$\u00A0${groupThousands(String(wholePesos))}`,
    cents: `,${String(remCents).padStart(2, '0')}`,
  }
}

// ---------- Exact unit-cost math (millionths of a peso) ----------

export const MAX_MONEY_CENTS = 9_007_199_254_740_991n
export const MAX_COST_MICROS = 999_999_999_999_999_999n

/**
 * Parses a typed es-CO unit cost ("$ 1.850,50", "1850,5") into millionths.
 * Dots are only thousands separators, so "1850.50" is rejected.
 */
export function parseCostInputToMicros(raw: string): bigint | null {
  const trimmed = raw.trim().replace(/^\$\s*/, '')
  const [intPart = '', fracPart, ...rest] = trimmed.split(',')
  if (rest.length > 0 || !/^(\d+|[1-9]\d{0,2}(\.\d{3})+)$/.test(intPart)) {
    return null
  }
  if (fracPart !== undefined && !/^\d{1,6}$/.test(fracPart)) return null
  const digits = intPart.replace(/\./g, '')
  if (digits.length > 12) return null
  return BigInt(digits) * 1_000_000n + BigInt((fracPart ?? '').padEnd(6, '0'))
}

export function formatMicrosToApiDecimal(micros: bigint): string {
  return `${micros / 1_000_000n}.${String(micros % 1_000_000n).padStart(6, '0')}`
}

/** Parses a non-negative API cost string (up to 6 decimals). */
export function parseApiDecimalToMicros(raw: string): bigint {
  const [intPart = '0', fracPart = ''] = raw.trim().split('.')
  return BigInt(intPart) * 1_000_000n + BigInt(fracPart.padEnd(6, '0').slice(0, 6))
}

/**
 * Change in the value of the stock on hand, rounded like the backend (ties away
 * from zero). Without stock the value does not change.
 */
export function computeValueDeltaCents(
  qtyMilli: bigint,
  currentMicros: bigint,
  newMicros: bigint,
): { deltaCents: bigint; overflow: boolean } {
  if (qtyMilli <= 0n) return { deltaCents: 0n, overflow: false }
  // thousandths x millionths = billionths of a peso; a cent is 10^7 of them.
  const product = qtyMilli * (newMicros - currentMicros)
  const abs = product < 0n ? -product : product
  const rounded = (abs + 5_000_000n) / 10_000_000n
  return {
    deltaCents: product < 0n ? -rounded : rounded,
    overflow: rounded > MAX_MONEY_CENTS,
  }
}

/** Formats a non-negative cost in millionths as "$ 1.912,50". */
export function formatCostMicros(micros: bigint, places = 2): string {
  const step = 10n ** BigInt(6 - places)
  const scaled = (micros + step / 2n) / step
  const unit = 10n ** BigInt(places)
  const frac = String(scaled % unit).padStart(places, '0')
  return `$\u00A0${groupThousands(String(scaled / unit))},${frac}`
}

/**
 * Formats two costs with 2 decimals, adding decimals only when different
 * values would otherwise look the same.
 */
export function formatCostPair(
  beforeRaw: string,
  afterRaw: string,
): { before: string; after: string } {
  const beforeMicros = parseApiDecimalToMicros(beforeRaw)
  const afterMicros = parseApiDecimalToMicros(afterRaw)
  let places = 2
  while (
    places < 6 &&
    beforeMicros !== afterMicros &&
    formatCostMicros(beforeMicros, places) ===
      formatCostMicros(afterMicros, places)
  ) {
    places += 1
  }
  return {
    before: formatCostMicros(beforeMicros, places),
    after: formatCostMicros(afterMicros, places),
  }
}

/** Control and invisible format characters are rejected or misleading, so replace them. */
export function sanitizeReason(raw: string): string {
  return raw.replace(/[\p{Cc}\p{Cf}]/gu, ' ')
}

/** One stock balance of a purchase: a product, or one of its lots, at a location. */
export function reversalKey(row: {
  location_id: string
  product_id: string
  batch_id: string | null
}): string {
  return `${row.location_id}:${row.product_id}:${row.batch_id ?? ''}`
}

export function formatPlural(n: number, one: string, many: string): string {
  return `${groupThousands(String(n))} ${n === 1 ? one : many}`
}

// ---------- Colombia (America/Bogota) date and time formatters ----------

const COT_TZ = 'America/Bogota'

const bogotaTimeFmt = new Intl.DateTimeFormat('es-CO', {
  timeZone: COT_TZ,
  hour: 'numeric',
  minute: '2-digit',
  hour12: true,
})

const shortDayFmt = new Intl.DateTimeFormat('es-CO', {
  timeZone: COT_TZ,
  day: 'numeric',
  month: 'short',
})

const weekdayShortFmt = new Intl.DateTimeFormat('es-CO', {
  timeZone: COT_TZ,
  weekday: 'short',
})

function noonBogota(ymd: string): Date {
  return new Date(`${ymd}T12:00:00-05:00`)
}

export function formatTimeInColombia(iso: string): string {
  return bogotaTimeFmt.format(new Date(iso))
}

export function formatShortDay(ymd: string): string {
  return shortDayFmt
    .format(noonBogota(ymd))
    .replace(' de ', ' ')
    .replace('.', '')
}

export function formatLongDay(ymd: string, todayYmd: string): string {
  const includeYear = ymd.slice(0, 4) !== todayYmd.slice(0, 4)
  const formatted = new Intl.DateTimeFormat('es-CO', {
    timeZone: COT_TZ,
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    ...(includeYear ? { year: 'numeric' } : {}),
  })
    .format(noonBogota(ymd))
    .replace(',', '')
  if (ymd === todayYmd) return `Hoy, ${formatted}`
  if (ymd === addDays(todayYmd, -1)) return `Ayer, ${formatted}`
  return formatted.charAt(0).toUpperCase() + formatted.slice(1)
}

export function formatMarginDay(ymd: string, todayYmd: string): string {
  if (ymd === todayYmd) return 'Hoy'
  if (ymd === addDays(todayYmd, -1)) return 'Ayer'
  const wd = weekdayShortFmt.format(noonBogota(ymd)).replace('.', '')
  return `${wd} ${formatShortDay(ymd)}`
}

export type DatePreset = {
  label: string
  from: string
  to: string
}

export function getDatePresets(todayYmd: string): ReadonlyArray<DatePreset> {
  const [y, m] = todayYmd.split('-').map(Number)
  const monthStart = `${String(y).padStart(4, '0')}-${String(m).padStart(2, '0')}-01`
  const prevMonthEnd = addDays(monthStart, -1)
  const prevMonthStart = `${prevMonthEnd.slice(0, 7)}-01`
  return [
    { label: 'Todas las fechas', from: '', to: '' },
    { label: 'Hoy', from: todayYmd, to: todayYmd },
    { label: 'Últimos 7 días', from: addDays(todayYmd, -6), to: todayYmd },
    { label: 'Últimos 30 días', from: addDays(todayYmd, -29), to: todayYmd },
    { label: 'Este mes', from: monthStart, to: todayYmd },
    { label: 'Mes pasado', from: prevMonthStart, to: prevMonthEnd },
  ]
}

export function getDateFilterLabel(
  from: string,
  to: string,
  todayYmd: string,
  /** False when the filter has no "all dates" choice. */
  allDates = true,
): string {
  const presets = getDatePresets(todayYmd)
  const match = presets.find(
    (p) => p.from === from && p.to === to && (allDates || p.from),
  )
  if (match) return match.label
  if (!from && !to) return 'Elegir fechas'
  if (from && to) {
    // A range with a limit can be too long, which only its years show.
    if (!allDates && from.slice(0, 4) !== to.slice(0, 4)) {
      return `${formatShortDate(from)} al ${formatShortDate(to)}`
    }
    return from === to
      ? formatShortDay(from)
      : `${formatShortDay(from)} al ${formatShortDay(to)}`
  }
  return from
    ? `Desde el ${formatShortDay(from)}`
    : `Hasta el ${formatShortDay(to)}`
}

export function buildEmptyFilterMessage(params: {
  type: KardexMovementType | ''
  locationName: string | null
  from: string
  to: string
}): string {
  const what = params.type ? MOVEMENT_TYPES[params.type].noneLabel : 'movimientos'
  const where = params.locationName ? ` en ${params.locationName}` : ''
  let when = ''
  if (params.from && params.to) {
    when =
      params.from === params.to
        ? ` el ${formatShortDay(params.from)}`
        : ` entre el ${formatShortDay(params.from)} y el ${formatShortDay(params.to)}`
  } else if (params.from) {
    when = ` desde el ${formatShortDay(params.from)}`
  } else if (params.to) {
    when = ` hasta el ${formatShortDay(params.to)}`
  }
  return `No hay ${what}${where}${when}`
}
