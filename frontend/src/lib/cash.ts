import type { components } from '@/api/schema'
import { dateInColombia, todayInColombia } from '@/lib/dates'
import { formatCop } from '@/lib/money'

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
