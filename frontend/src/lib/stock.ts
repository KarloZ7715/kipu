// Stock adjustments and physical counts. Quantities are exact thousandths
// (NUMERIC(14,3)), never floats.
import type { components } from '@/api/schema'
import {
  formatQuantityParts,
  milliToQtyString,
  REASON_LABELS,
} from '@/lib/kardex'
import { normalizeDecimalString, parseDecimalToMilli } from '@/lib/money'
import type { Role } from '@/lib/roles'

export type ReasonCode =
  components['schemas']['AdjustStockInputBody']['reason_code']
export type Direction = 'out' | 'in'

/** A typed quantity in thousandths. Null while it is empty or unreadable. */
export function parseQuantityInput(raw: string): bigint | null {
  const normalized = normalizeDecimalString(raw)
  return normalized === null ? null : parseDecimalToMilli(normalized)
}

/** "-2500n" as "−2,5". */
export function formatMilli(milli: bigint): string {
  return formatQuantityParts(milliToQtyString(milli)).text
}

/** What the balance becomes, and whether it would take out more than there is. */
export function projectStock(
  todayMilli: bigint,
  direction: Direction,
  quantityMilli: bigint,
): { afterMilli: bigint; exceeds: boolean } {
  if (direction === 'in') {
    return { afterMilli: todayMilli + quantityMilli, exceeds: false }
  }
  return {
    afterMilli: todayMilli - quantityMilli,
    exceeds: quantityMilli > todayMilli,
  }
}

/** A return is not a reason code: it is its own kind of disposal. */
export type AdjustReason = ReasonCode | 'supplier_return'

export type ReasonOption = {
  code: AdjustReason
  label: string
  disabled?: boolean
}

const WRITEOFF_REASONS: ReasonCode[] = ['shrinkage', 'damage', 'theft']
const ADJUSTMENT_REASONS: ReasonCode[] = ['count_error', 'other']

/** The reasons offered for a direction and the balance being changed. */
export function reasonOptions(
  direction: Direction,
  { requiresLot, isExpired }: { requiresLot: boolean; isExpired: boolean },
): ReasonOption[] {
  const option = (code: ReasonCode): ReasonOption => ({
    code,
    label: REASON_LABELS[code],
  })
  if (direction === 'in') return ADJUSTMENT_REASONS.map(option)
  const expired = requiresLot && isExpired
  return [
    ...(expired ? [option('expired')] : []),
    ...(requiresLot
      ? [{ code: 'supplier_return' as const, label: 'Devolución al proveedor' }]
      : []),
    ...WRITEOFF_REASONS.map((code) => ({
      ...option(code),
      // Stock that expired was not damaged or lost to shrinkage.
      disabled: expired && code !== 'theft',
    })),
    // An expired lot only leaves as a disposal a supervisor approves.
    ...ADJUSTMENT_REASONS.map((code) => ({
      ...option(code),
      disabled: expired,
    })),
  ]
}

export type AdjustmentRoute =
  | {
      endpoint: 'adjustments'
      type: components['schemas']['AdjustStockInputBody']['type']
    }
  | {
      endpoint: 'batch-disposals'
      kind: 'writeoff'
      reasonCode: NonNullable<
        components['schemas']['DisposeBatchInputBody']['reason_code']
      >
    }
  | { endpoint: 'batch-disposals'; kind: 'supplier_return' }

/** Which endpoint records a reason. */
export function routeAdjustment(
  direction: Direction,
  reason: AdjustReason,
  requiresLot: boolean,
): AdjustmentRoute {
  if (direction === 'in') {
    return { endpoint: 'adjustments', type: 'adjustment_in' }
  }
  if (reason === 'count_error' || reason === 'other') {
    return { endpoint: 'adjustments', type: 'adjustment_out' }
  }
  if (reason === 'supplier_return') {
    return { endpoint: 'batch-disposals', kind: 'supplier_return' }
  }
  if (requiresLot) {
    return { endpoint: 'batch-disposals', kind: 'writeoff', reasonCode: reason }
  }
  return { endpoint: 'adjustments', type: 'writeoff' }
}

/** Warehouse always needs a supervisor; so does every lot write-off. */
export function needsApproval(
  role: Role,
  route: AdjustmentRoute | null,
): boolean {
  return role === 'warehouse' || route?.endpoint === 'batch-disposals'
}

export type CountComparison = {
  status: 'match' | 'short' | 'over'
  /** Always positive: how much is missing or left over. */
  gapMilli: bigint
}

export function compareCount(
  systemMilli: bigint,
  countedMilli: bigint,
): CountComparison {
  const difference = countedMilli - systemMilli
  if (difference === 0n) return { status: 'match', gapMilli: 0n }
  return difference < 0n
    ? { status: 'short', gapMilli: -difference }
    : { status: 'over', gapMilli: difference }
}

export function comparisonLabel({ status, gapMilli }: CountComparison): string {
  if (status === 'match') return 'Cuadra'
  const verb = status === 'short' ? 'Faltan' : 'Sobran'
  return `${verb} ${formatMilli(gapMilli)}`
}

type ProductBatches = components['schemas']['ProductBatchesOutputBody']

/**
 * The balances that can be counted or adjusted. A product without lots has no
 * balance row until its first movement, which is a balance of zero. Its
 * `location_id` is empty: writes omit it and the server uses the only location.
 * After lots are turned off the server still lists the old, empty lots, which
 * no longer take stock.
 */
export function stockBalances(
  stock: Pick<ProductBatches, 'requires_lot' | 'batches'>,
): ProductBatches['batches'] {
  if (stock.requires_lot) return stock.batches
  const own = stock.batches.filter((b) => b.batch_id === null)
  if (own.length > 0) return own
  return [
    {
      batch_id: null,
      expires_on: null,
      is_expired: false,
      location_id: '',
      location_name: '',
      lot_code: null,
      quantity: '0.000',
      stock_version: null,
    },
  ]
}

/**
 * The base units of "3 cajas + 4 und". Empty entries count as zero; null when
 * one is unreadable, does not give exact thousandths, or nothing was typed.
 */
export function sumPresentations(
  entries: ReadonlyArray<{ factor: string; count: string }>,
  loose: string,
): bigint | null {
  let total = 0n
  let typed = false
  for (const { factor, count } of [...entries, { factor: '1', count: loose }]) {
    if (!count.trim()) continue
    const countMilli = parseQuantityInput(count)
    const factorMilli = parseDecimalToMilli(factor)
    if (countMilli === null || factorMilli === null) return null
    const product = countMilli * factorMilli
    if (product % 1000n !== 0n) return null
    total += product / 1000n
    typed = true
  }
  return typed ? total : null
}
