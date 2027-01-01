// What a return sends to the API. Quantities are in base units.
import type { components } from '@/api/schema'
import type { PaymentMethod } from '@/lib/cash'
import { milliToQtyString, parseQtyToMilli } from '@/lib/kardex'
import { formatDecimalInput } from '@/lib/money'
import type { Sale } from '@/lib/receipt'
import { formatMilli, parseQuantityInput } from '@/lib/stock'

type Schemas = components['schemas']
export type ReturnableStock = Schemas['ReturnableStockBody']
export type SaleReturns = Schemas['SaleReturnsOutputBody']
export type ReturnItem = Schemas['ReturnItemInputBody']
export type RefundDue = Schemas['RefundDueBody']
type Refund = Schemas['RefundBody']
export type Destination = ReturnItem['destination']

/** What the receipt of a sale must warn about. */
export type ReturnStatus = 'none' | 'partial' | 'voided'

export function returnStatus(returns: SaleReturns['returns']): ReturnStatus {
  if (returns.some((r) => r.kind === 'void')) return 'voided'
  return returns.length > 0 ? 'partial' : 'none'
}

/** Where returned stock went, as the history tells it. */
export const DESTINATION_OUTCOMES: Record<Destination, string> = {
  restock: 'Reingresó a stock',
  writeoff: 'Merma / dañado',
}

/** What someone typed for one lot of a line. */
export type ReturnEntry = { quantity: string; destination: Destination }
export type ReturnEntries = Record<string, ReturnEntry>

export const NO_ENTRY: ReturnEntry = { quantity: '', destination: 'restock' }

/** Stock of an expired lot never goes back on sale. */
export function destinationOf(
  stock: ReturnableStock,
  entry: ReturnEntry,
): Destination {
  return stock.expired ? 'writeoff' : entry.destination
}

/** What is wrong with a quantity, or null. An empty one means none. */
export function quantityError(
  stock: ReturnableStock,
  entry: ReturnEntry,
): string | null {
  if (!entry.quantity.trim()) return null
  const milli = parseQuantityInput(entry.quantity)
  if (milli === null) return 'Escribe una cantidad. Ejemplo: 1 o 0,5'
  const left = parseQtyToMilli(stock.remaining)
  return milli > left ? `Solo quedan ${formatMilli(left)} por devolver.` : null
}

/** The items to send, or null while a quantity is wrong. */
export function returnItems(
  stock: ReturnableStock[],
  entries: ReturnEntries,
): ReturnItem[] | null {
  const items: ReturnItem[] = []
  for (const row of stock) {
    const entry = entries[row.allocation_id] ?? NO_ENTRY
    if (quantityError(row, entry)) return null
    const milli = parseQuantityInput(entry.quantity)
    if (!milli) continue
    items.push({
      allocation_id: row.allocation_id,
      quantity: milliToQtyString(milli),
      destination: destinationOf(row, entry),
    })
  }
  return items
}

/** Fills in all that is left, keeping the destinations already chosen. */
export function returnEverything(
  stock: ReturnableStock[],
  entries: ReturnEntries,
): ReturnEntries {
  return Object.fromEntries(
    stock.map((row) => [
      row.allocation_id,
      {
        ...(entries[row.allocation_id] ?? NO_ENTRY),
        quantity: formatDecimalInput(row.remaining),
      },
    ]),
  )
}

/** Giving a whole sale back at once voids it. */
export function returnKind(
  returns: SaleReturns,
  items: ReturnItem[],
): 'return' | 'void' {
  const isWhole =
    returns.returns.length === 0 &&
    returns.stock.every((row) =>
      items.some(
        (item) =>
          item.allocation_id === row.allocation_id &&
          parseQtyToMilli(item.quantity) === parseQtyToMilli(row.sold),
      ),
    )
  return isWhole ? 'void' : 'return'
}

/** What the customer receives with a method: cash is rounded to $ 50. */
export function refundCents(due: RefundDue, method: PaymentMethod): number {
  return method === 'cash' ? due.cash_cents : due.money_cents
}

/** Debt first, and the rest with one method. */
export function buildRefunds(
  due: RefundDue,
  method: PaymentMethod,
  reference: string,
): Refund[] {
  const refunds: Refund[] = []
  if (due.on_account_cents > 0) {
    refunds.push({ method: 'on_account', amount_cents: due.on_account_cents })
  }
  const cents = refundCents(due, method)
  if (cents > 0) {
    refunds.push({
      method,
      amount_cents: cents,
      ...(hasReference(method) &&
        reference.trim() && { reference_code: reference.trim() }),
    })
  }
  return refunds
}

/** Whether a refund leaves a voucher to check later. */
export function hasReference(method: PaymentMethod): boolean {
  return method !== 'cash' && method !== 'store_credit'
}

/** Ways to give money back. Store credit needs a customer who can spend it. */
export function refundMethods(sale: Sale): PaymentMethod[] {
  const methods: PaymentMethod[] = [
    'cash',
    'nequi',
    'daviplata',
    'bre_b',
    'bank_transfer',
    'debit_card',
    'credit_card',
  ]
  return sale.customer_id && !sale.buyer_suppressed
    ? [...methods, 'store_credit']
    : methods
}

/** The method the customer paid most with, among those that give money back. */
export function defaultRefundMethod(sale: Sale): PaymentMethod {
  const allowed = refundMethods(sale)
  const [main] = sale.payments
    .filter((payment) => allowed.includes(payment.method))
    .sort((a, b) => b.amount_cents - a.amount_cents)
  return main?.method ?? 'cash'
}
