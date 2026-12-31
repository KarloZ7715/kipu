// What the report pages compute from the answers of the API.
import type { components } from '@/api/schema'
import { parseValidCalendarDate, parseQtyToMilli } from '@/lib/kardex'
import { type BaseUnit, formatCop, getBaseUnitShortLabel } from '@/lib/money'
import { formatMilli } from '@/lib/stock'

type Schemas = components['schemas']
export type SalesFigures = Schemas['SalesFiguresBody']
export type SalesDay = Schemas['SalesDayBody']

/** The API answers at most this many days. */
const MAX_DAYS = 366

export type Period = { from: string; to: string }

const daysBetween = (from: string, to: string) =>
  (Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) /
  86_400_000

/**
 * The period of a URL. Without dates it is this month so far, and one missing
 * end is filled in. Null when the range is backwards or over a year.
 */
export function readPeriod(params: URLSearchParams, today: string): Period | null {
  const from = parseValidCalendarDate(params.get('date_from'))
  const to = parseValidCalendarDate(params.get('date_to'))
  const end = to || today
  const start = from || `${end.slice(0, 7)}-01`
  const days = daysBetween(start, end) + 1
  return days >= 1 && days <= MAX_DAYS ? { from: start, to: end } : null
}

/**
 * What the date filter shows: the period, or the dates of the URL as they are
 * when they are not a valid one, so they can be corrected.
 */
export function filterDates(params: URLSearchParams, today: string): Period {
  return (
    readPeriod(params, today) ?? {
      from: parseValidCalendarDate(params.get('date_from')),
      to: parseValidCalendarDate(params.get('date_to')),
    }
  )
}

/** A link to another report that keeps the dates of the current URL. */
export function withPeriod(path: string, search: string): string {
  const current = new URLSearchParams(search)
  const kept = new URLSearchParams()
  for (const key of ['date_from', 'date_to']) {
    const value = current.get(key)
    if (value) kept.set(key, value)
  }
  const query = kept.toString()
  return query ? `${path}?${query}` : path
}

const format = (options: Intl.DateTimeFormatOptions) => {
  const formatter = new Intl.DateTimeFormat('es-CO', {
    timeZone: 'UTC',
    ...options,
  })
  return (day: string) => formatter.format(new Date(`${day}T00:00:00Z`))
}
const weekdayName = format({ weekday: 'long' })
const monthName = format({ month: 'long' })
const capitalized = (text: string) => text[0].toUpperCase() + text.slice(1)
const dayNumber = (day: string) => Number(day.slice(8))
const shortMonth = (day: string) => monthName(day).slice(0, 3)

/** "2026-12-30" as "Miércoles 30 de diciembre". */
export const longDay = (day: string) =>
  `${capitalized(weekdayName(day))} ${dayNumber(day)} de ${monthName(day)}`

/** "2026-12-30" as "Miércoles 30 dic". */
const rowDay = (day: string) =>
  `${capitalized(weekdayName(day))} ${dayNumber(day)} ${shortMonth(day)}`

/** "Diciembre, hasta hoy". */
export const monthSoFar = (today: string) =>
  `${capitalized(monthName(today))}, hasta hoy`

export const todayTitle = (today: string) =>
  `Hoy, ${weekdayName(today)} ${dayNumber(today)}`

export function periodTitle({ from, to }: Period): string {
  if (from === to) return longDay(from)
  if (from.slice(0, 7) === to.slice(0, 7)) {
    return `Del ${dayNumber(from)} al ${dayNumber(to)} de ${monthName(to)}`
  }
  const year = (day: string) =>
    from.slice(0, 4) === to.slice(0, 4) ? '' : ` de ${day.slice(0, 4)}`
  return `Del ${dayNumber(from)} de ${monthName(from)}${year(from)} al ${dayNumber(to)} de ${monthName(to)}${year(to)}`
}

export type SalesBucket = SalesFigures & {
  key: string
  /** For a table row. */
  label: string
  /** For the axis of a chart. */
  shortLabel: string
}

/** Past this many days a bar per day is too thin, so months are shown. */
const MAX_DAILY_BARS = 62
export const showsMonths = (days: SalesDay[]) => days.length > MAX_DAILY_BARS

export function salesBuckets(days: SalesDay[]): SalesBucket[] {
  if (!showsMonths(days)) {
    return days.map((day) => ({
      ...day,
      key: day.date,
      label: rowDay(day.date),
      shortLabel: `${dayNumber(day.date)} ${shortMonth(day.date)}`,
    }))
  }
  const months = new Map<string, SalesBucket>()
  for (const { date, ...figures } of days) {
    const key = date.slice(0, 7)
    const month = months.get(key)
    if (!month) {
      months.set(key, {
        ...figures,
        key,
        label: `${capitalized(monthName(date))} de ${date.slice(0, 4)}`,
        shortLabel: shortMonth(date),
      })
      continue
    }
    for (const name of Object.keys(figures) as (keyof SalesFigures)[]) {
      month[name] += figures[name]
    }
  }
  return [...months.values()]
}

/**
 * Round values for an axis that covers every amount and zero, in cents, from
 * the lowest up. Amounts below zero come from days with more returned than sold.
 */
export function axisTicks(amounts: number[], wanted = 3): number[] {
  const max = Math.max(0, ...amounts)
  const min = Math.min(0, ...amounts)
  if (max === min) return [0]
  const rough = (max - min) / wanted
  const power = 10 ** Math.floor(Math.log10(rough))
  const step = [1, 2, 3, 5, 10].find((n) => n * power >= rough)! * power
  const ticks: number[] = []
  for (let n = Math.floor(min / step); n <= Math.ceil(max / step); n += 1) {
    ticks.push(n * step)
  }
  return ticks
}

/**
 * An amount in whole pesos, with halves rounded away from zero. The files keep
 * the cents.
 */
export const wholeCop = (cents: number) =>
  formatCop(Math.sign(cents) * Math.round(Math.abs(cents) / 100) * 100 || 0)

/** Cents as "$ 900 mil" or "$ 1,2 M", for an axis. */
export function compactCop(cents: number): string {
  const pesos = Math.abs(cents) / 100
  const sign = cents < 0 ? '-' : ''
  const short = (n: number) =>
    String(Math.round(n * 10) / 10).replace('.', ',')
  if (pesos >= 1_000_000) return `${sign}$ ${short(pesos / 1_000_000)} M`
  if (pesos >= 1_000) return `${sign}$ ${short(pesos / 1_000)} mil`
  return formatCop(cents)
}

/** Indexes of up to `count` labels, evenly spread from the first. */
export function labelIndexes(length: number, count: number): number[] {
  const step = Math.max(1, Math.ceil(length / Math.max(1, count)))
  return Array.from({ length: Math.ceil(length / step) }, (_, i) => i * step)
}

/** Profit over income, as "31 %". Null when nothing came in. */
export function margin(profitCents: number, netCents: number): string | null {
  if (netCents <= 0) return null
  return `${Math.round((profitCents / netCents) * 100)} %`
}

export const stockLabel = (quantity: string, unit: BaseUnit) =>
  `${formatMilli(parseQtyToMilli(quantity))} ${getBaseUnitShortLabel(unit)}`

/** The first day of the month of a date. */
export const monthStart = (day: string) => `${day.slice(0, 7)}-01`

export const salesCount = (count: number) =>
  `${count.toLocaleString('es-CO')} ${count === 1 ? 'venta' : 'ventas'}`

export const returnsCount = (count: number) =>
  `${count.toLocaleString('es-CO')} ${count === 1 ? 'devolución' : 'devoluciones'}`

export const PAGE_SIZE = 50

export const paging = (page: number) => ({
  limit: PAGE_SIZE,
  offset: (page - 1) * PAGE_SIZE,
})
