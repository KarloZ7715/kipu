// Lot and expiry helpers shared by the catalog, the stock alerts, and the lot
// view. Whether a lot expired is always the server's answer (`is_expired`); the
// browser's clock only words how far away a date is.
import type { components } from '@/api/schema'
import { parseQtyToMilli } from '@/lib/kardex'
import { normalizeLotCode } from '@/lib/purchase-draft'
import { formatMilli, parseQuantityInput } from '@/lib/stock'

type Batch = components['schemas']['ProductBatchBody']

export function hasLotsModule(
  user: { enabled_modules?: string[] | null } | null | undefined,
): boolean {
  return Boolean(user?.enabled_modules?.includes('lots'))
}

/** Calendar days from `today` to a YYYY-MM-DD date; negative in the past. */
export function daysUntil(date: string, today: string): number {
  const day = (value: string) => Date.parse(`${value}T00:00:00Z`)
  return Math.round((day(date) - day(today)) / 86_400_000)
}

/** daysUntil kept on the side of today that the server says the lot is on. */
export function batchDaysLeft(
  batch: { expires_on: string | null; is_expired: boolean },
  today: string,
): number {
  const days = batch.expires_on ? daysUntil(batch.expires_on, today) : 0
  return batch.is_expired ? Math.min(days, -1) : Math.max(days, 0)
}

export function expiryDayCopy(days: number): string {
  if (days < 0) return days === -1 ? 'Hace 1 día' : `Hace ${-days} días`
  if (days === 0) return 'Vence hoy'
  if (days === 1) return 'Vence mañana'
  return `Quedan ${days} días`
}

/** A lot this close to expiring is worth selling first. */
export const SOON_DAYS = 90

export type LotStatus = 'expired' | 'soon' | null

export function lotStatus(isExpired: boolean, daysLeft: number): LotStatus {
  if (isExpired) return 'expired'
  return daysLeft <= SOON_DAYS ? 'soon' : null
}

export const EXPIRING_WINDOWS = [
  { days: 30, label: '30 días' },
  { days: 90, label: '90 días' },
  { days: 180, label: '6 meses' },
] as const

export type ExpiringWindow = (typeof EXPIRING_WINDOWS)[number]

export function parseExpiringWindow(raw: string | null): ExpiringWindow {
  return (
    EXPIRING_WINDOWS.find((w) => String(w.days) === raw) ?? EXPIRING_WINDOWS[1]
  )
}

export type AlertsTab = 'negativo' | 'bajo' | 'vencer'

/**
 * The tab the alerts open on. Null while the address names none and the counts
 * that decide it are still unknown.
 */
export function resolveAlertsTab(
  param: string | null,
  counts: { negative_count: number; expired_count: number } | undefined,
  showExpiring: boolean,
): AlertsTab | null {
  if (param === 'negativo' || param === 'bajo') return param
  if (param === 'vencer') {
    if (showExpiring) return 'vencer'
    if (!counts) return null
    return 'negativo'
  }
  if (param) return 'negativo'
  if (!counts) return null
  if (counts.negative_count > 0) return 'negativo'
  if (showExpiring && counts.expired_count > 0) return 'vencer'
  return 'negativo'
}

/** What the "Alertas" badge adds up. Lots about to expire never count. */
export function alertsBadge(
  negative: number,
  expired: number,
): { count: number; label: string } {
  const parts = [
    ...(negative > 0 ? [`${negative} en negativo`] : []),
    ...(expired > 0
      ? [expired === 1 ? '1 lote vencido' : `${expired} lotes vencidos`]
      : []),
  ]
  return { count: negative + expired, label: parts.join(' y ') }
}

/** The lots of a product, apart from the ones that ran out. */
export function splitLots(batches: readonly Batch[]): {
  /** One per lot and location with stock, soonest expiry first. */
  stocked: Batch[]
  /** One per lot without stock anywhere. */
  depleted: Batch[]
  lotCount: number
  totalMilli: bigint
} {
  const lots = batches.filter((b) => b.batch_id !== null)
  const stocked = lots.filter((b) => parseQtyToMilli(b.quantity) !== 0n)
  const live = new Set(stocked.map((b) => b.batch_id))
  const depleted = new Map(
    lots.filter((b) => !live.has(b.batch_id)).map((b) => [b.batch_id, b]),
  )
  return {
    stocked,
    depleted: [...depleted.values()],
    lotCount: live.size,
    totalMilli: stocked.reduce((sum, b) => sum + parseQtyToMilli(b.quantity), 0n),
  }
}

export type LocationStock = {
  locationId: string
  locationName: string
  milli: bigint
}

/** The stock without a lot, per location: what turning lots on has to assign. */
export function unassignedStock(batches: readonly Batch[]): LocationStock[] {
  return batches.flatMap((b) => {
    const milli = parseQtyToMilli(b.quantity)
    return b.batch_id === null && milli !== 0n
      ? [{ locationId: b.location_id, locationName: b.location_name, milli }]
      : []
  })
}

export type LotRow = {
  key: string
  lotCode: string
  expiresOn: string
  /** As typed, with a comma for decimals. */
  quantity: string
}

export type LotRowErrors = Partial<
  Record<'lotCode' | 'expiresOn' | 'quantity', string>
>

/** What is left of `totalMilli` after the rows, never below zero. */
export function remainingMilli(rows: readonly LotRow[], totalMilli: bigint): bigint {
  const left = totalMilli - assignedMilli(rows)
  return left > 0n ? left : 0n
}

export function assignedMilli(rows: readonly LotRow[]): bigint {
  return rows.reduce(
    (sum, row) => sum + (parseQuantityInput(row.quantity) ?? 0n),
    0n,
  )
}

export function assignmentCounter(
  rows: readonly LotRow[],
  totalMilli: bigint,
  unit: string,
): { done: boolean; text: string } {
  const assigned = assignedMilli(rows)
  const gap = totalMilli - assigned
  if (gap > 0n) {
    return { done: false, text: `Faltan ${formatMilli(gap)} ${unit} por asignar` }
  }
  if (gap < 0n) {
    return { done: false, text: `Sobran ${formatMilli(-gap)} ${unit}` }
  }
  return {
    done: true,
    text: `Asignadas ${formatMilli(assigned)} de ${formatMilli(totalMilli)} ${unit} ✓`,
  }
}

/**
 * Mirrors the server's rules for the lots of one request. An expired date is
 * accepted: the stock exists and has to be written off.
 */
export function validateLotRows(
  rows: readonly LotRow[],
): Record<string, LotRowErrors> {
  const errors: Record<string, LotRowErrors> = {}
  const expiryByLot = new Map<string, string>()
  for (const row of rows) {
    const found: LotRowErrors = {}
    const code = normalizeLotCode(row.lotCode)
    if (!row.lotCode.trim()) {
      found.lotCode = 'Escribe el lote.'
    } else if (!code) {
      found.lotCode = 'Usa letras, números y . / _ - (máximo 40).'
    }
    if (!row.expiresOn) {
      found.expiresOn = 'Escribe cuándo vence.'
    } else if (row.expiresOn > '2100-12-31' || row.expiresOn < '2000-01-01') {
      found.expiresOn = 'Revisa el año de vencimiento.'
    } else if (code) {
      const seen = expiryByLot.get(code)
      if (seen && seen !== row.expiresOn) {
        found.expiresOn = `El lote ${code} tiene otro vencimiento en otra fila.`
      }
      expiryByLot.set(code, seen ?? row.expiresOn)
    }
    const quantity = parseQuantityInput(row.quantity)
    if (quantity === null || quantity <= 0n) {
      found.quantity = 'Escribe una cantidad mayor a 0.'
    }
    if (Object.keys(found).length > 0) errors[row.key] = found
  }
  return errors
}

export type LotTrackingRefusal =
  | { kind: 'stock_changed'; totalMilli: bigint }
  | { kind: 'negative'; totalMilli: bigint }
  | { kind: 'lot_conflict'; lotCode: string; expiresOn: string }
  | { kind: 'stock_in_lots' }
  | { kind: 'busy' }
  | { kind: 'forbidden' }
  | { kind: 'other' }

/** Reads why PUT /products/{id}/lot-tracking was refused, by its error shape. */
export function lotTrackingRefusal(
  status: number | undefined,
  problems: ReadonlyArray<{ location: string; value: unknown }>,
): LotTrackingRefusal {
  if (status === 403) return { kind: 'forbidden' }
  if (status !== 409) return { kind: 'other' }
  if (problems.length === 0) return { kind: 'busy' }
  if (problems.some((p) => p.location === 'body.requires_lot')) {
    return { kind: 'stock_in_lots' }
  }
  const values = problems
    .filter((p) => p.location === 'body.assignments')
    .map((p) => (p.value ?? {}) as Record<string, unknown>)
  if (values.length === 0) return { kind: 'other' }
  const conflict = values.find(
    (v) => typeof v.lot_code === 'string' && typeof v.expires_on === 'string',
  )
  if (conflict) {
    return {
      kind: 'lot_conflict',
      lotCode: conflict.lot_code as string,
      expiresOn: conflict.expires_on as string,
    }
  }
  const quantities = values.flatMap((v) =>
    typeof v.location_id === 'string' && typeof v.quantity === 'string'
      ? [parseQtyToMilli(v.quantity)]
      : [],
  )
  const negative = quantities.filter((q) => q < 0n)
  const sum = (list: bigint[]) => list.reduce((a, b) => a + b, 0n)
  return negative.length > 0
    ? { kind: 'negative', totalMilli: sum(negative) }
    : { kind: 'stock_changed', totalMilli: sum(quantities) }
}
