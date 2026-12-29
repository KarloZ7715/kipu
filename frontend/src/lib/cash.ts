import type { components } from '@/api/schema'
import { dateInColombia, todayInColombia } from '@/lib/dates'
import { formatCop, parseCopInput } from '@/lib/money'

export type PaymentMethod = components['schemas']['PaymentTotalBody']['method']

export const PAYMENT_LABELS: Record<PaymentMethod, string> = {
  cash: 'Efectivo',
  nequi: 'Nequi',
  daviplata: 'Daviplata',
  bre_b: 'Bre-B',
  bank_transfer: 'Transferencia',
  debit_card: 'Tarjeta débito',
  credit_card: 'Tarjeta crédito',
  store_credit: 'Saldo a favor',
  on_account: 'Fiado',
}

const DATE_TIME: Intl.DateTimeFormatOptions = {
  timeZone: 'America/Bogota',
  day: 'numeric',
  month: 'short',
  hour: 'numeric',
  minute: '2-digit',
}
const dateTime = new Intl.DateTimeFormat('es-CO', DATE_TIME)
const dateTimeWithYear = new Intl.DateTimeFormat('es-CO', {
  ...DATE_TIME,
  year: 'numeric',
})

/** An instant in Colombia, with the year only when it is not this one. */
export function formatDateTime(instant: string): string {
  const isThisYear =
    dateInColombia(instant).slice(0, 4) === todayInColombia().slice(0, 4)
  return (isThisYear ? dateTime : dateTimeWithYear).format(new Date(instant))
}

const timeOfDay = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'America/Bogota',
  hour: 'numeric',
  minute: '2-digit',
})

/** Who opened a register and when, with the date only if it was not today. */
export function describeOpening(name: string, openedAt: string): string {
  const when =
    dateInColombia(openedAt) === todayInColombia()
      ? `a las ${timeOfDay.format(new Date(openedAt))}`
      : `el ${formatDateTime(openedAt)}`
  // "a. m." already ends the sentence.
  return `La abrió ${name} ${when}${when.endsWith('.') ? '' : '.'}`
}

// The API's limit for an opening, a count and a movement: $ 1.000.000.000.
const MAX_CASH_CENTS = 100_000_000_000n

export const CASH_OVER_LIMIT = 'El monto supera el máximo permitido.'

/** A typed cash amount. `cents` is null when it is unreadable or over the limit. */
export function parseCashInput(raw: string): {
  cents: number | null
  overLimit: boolean
} {
  const total = parseCopInput(raw)
  const overLimit = total !== null && total > MAX_CASH_CENTS
  return { cents: total === null || overLimit ? null : Number(total), overLimit }
}

/** Left in sessionStorage for the login page when a session expires mid-retry. */
export const UNCONFIRMED_MOVEMENT_KEY = 'kipu:unconfirmed-cash-movement'

export type CashResult = {
  tone: 'even' | 'short' | 'over'
  label: string
}

/** Says in words what a session's counted minus expected cash means. */
export function describeDiscrepancy(cents: number): CashResult {
  if (cents === 0) return { tone: 'even', label: 'Cuadra' }
  return cents < 0
    ? { tone: 'short', label: `Faltan ${formatCop(-cents)}` }
    : { tone: 'over', label: `Sobran ${formatCop(cents)}` }
}
