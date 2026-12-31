import { describe, expect, it } from 'vitest'
import { getDateFilterLabel } from '@/lib/kardex'
import {
  axisTicks,
  compactCop,
  filterDates,
  labelIndexes,
  margin,
  periodTitle,
  readPeriod,
  returnsCount,
  type SalesDay,
  salesBuckets,
  stockLabel,
  wholeCop,
  withPeriod,
} from '@/lib/reports'

const TODAY = '2026-12-30'
const period = (query: string) => readPeriod(new URLSearchParams(query), TODAY)

describe('readPeriod', () => {
  it('is this month so far by default', () => {
    expect(period('')).toEqual({ from: '2026-12-01', to: TODAY })
  })

  it('fills in a missing end', () => {
    expect(period('date_from=2026-11-15')).toEqual({ from: '2026-11-15', to: TODAY })
    expect(period('date_to=2026-11-15')).toEqual({ from: '2026-11-01', to: '2026-11-15' })
  })

  it('refuses a range that is backwards or over a year', () => {
    expect(period('date_from=2026-12-02&date_to=2026-12-01')).toBeNull()
    expect(period('date_from=2025-12-30&date_to=2026-12-30')).toEqual({
      from: '2025-12-30',
      to: '2026-12-30',
    })
    expect(period('date_from=2025-12-29&date_to=2026-12-30')).toBeNull()
  })

  it('ignores a date that does not exist', () => {
    expect(period('date_from=2026-02-30')).toEqual({ from: '2026-12-01', to: TODAY })
  })
})

describe('filterDates', () => {
  const dates = (query: string) => filterDates(new URLSearchParams(query), TODAY)

  it('shows the period when it is valid', () => {
    expect(dates('date_from=2026-11-15')).toEqual({ from: '2026-11-15', to: TODAY })
  })

  it('keeps the dates of an invalid range as they were written', () => {
    expect(dates('date_from=2026-12-02&date_to=2026-12-01')).toEqual({
      from: '2026-12-02',
      to: '2026-12-01',
    })
    expect(dates('date_from=2027-01-05')).toEqual({ from: '2027-01-05', to: '' })
  })
})

describe('the date filter label without "all dates"', () => {
  const label = (from: string, to: string) =>
    getDateFilterLabel(from, to, TODAY, false)

  it('never says all dates', () => {
    expect(label('', '')).toBe('Elegir fechas')
    expect(getDateFilterLabel('', '', TODAY)).toBe('Todas las fechas')
  })

  it('names a partial or backwards range', () => {
    expect(label('2027-01-05', '')).toMatch(/^Desde el 5 ene/)
    expect(label('', '2026-12-01')).toMatch(/^Hasta el 1 dic/)
    expect(label('2026-12-02', '2026-12-01')).toMatch(/^2 dic.* al 1 dic/)
  })

  it('shows the years of a range across them', () => {
    expect(label('2025-01-01', '2026-12-01')).toBe('1 ene 2025 al 1 dic 2026')
  })
})

it('keeps only the period between reports', () => {
  const search = '?date_from=2026-11-01&date_to=2026-11-30&page=3&orden=ingresos'
  expect(withPeriod('/reportes/sin-ventas', search)).toBe(
    '/reportes/sin-ventas?date_from=2026-11-01&date_to=2026-11-30',
  )
  expect(withPeriod('/reportes', '?date_to=2026-11-30')).toBe(
    '/reportes?date_to=2026-11-30',
  )
  expect(withPeriod('/reportes/productos', '?page=2')).toBe('/reportes/productos')
})

it('counts returns', () => {
  expect(returnsCount(1)).toBe('1 devolución')
  expect(returnsCount(1_200)).toBe('1.200 devoluciones')
})

it('names a period', () => {
  const title = (from: string, to: string) => periodTitle({ from, to })
  expect(title(TODAY, TODAY)).toBe('Miércoles 30 de diciembre')
  expect(title('2026-12-01', TODAY)).toBe('Del 1 al 30 de diciembre')
  expect(title('2026-11-28', '2026-12-03')).toBe('Del 28 de noviembre al 3 de diciembre')
  expect(title('2025-12-28', '2026-01-03')).toBe(
    'Del 28 de diciembre de 2025 al 3 de enero de 2026',
  )
})

describe('salesBuckets', () => {
  const day = (date: string, cents: number): SalesDay => ({
    date,
    sale_count: 1,
    return_count: 0,
    sold_cents: cents,
    returned_cents: 0,
    total_cents: cents,
    net_cents: cents,
    cost_cents: 0,
    profit_cents: cents,
    cash_rounding_cents: 0,
  })
  const days = (count: number) =>
    Array.from({ length: count }, (_, i) =>
      day(new Date(Date.UTC(2026, 9, 1 + i)).toISOString().slice(0, 10), 100),
    )

  it('keeps the days of a short period', () => {
    const buckets = salesBuckets(days(62))
    expect(buckets).toHaveLength(62)
    expect(buckets[0]).toMatchObject({ label: 'Jueves 1 oct', shortLabel: '1 oct' })
  })

  it('adds up the months of a long one, without changing the days', () => {
    const input = days(63)
    const buckets = salesBuckets(input)
    expect(buckets.map((b) => [b.label, b.total_cents, b.sale_count])).toEqual([
      ['Octubre de 2026', 3_100, 31],
      ['Noviembre de 2026', 3_000, 30],
      ['Diciembre de 2026', 200, 2],
    ])
    expect(input[0].total_cents).toBe(100)
  })
})

describe('axisTicks', () => {
  it('covers the amounts with round steps', () => {
    expect(axisTicks([88_000_000, 41_200_000])).toEqual([
      0, 30_000_000, 60_000_000, 90_000_000,
    ])
  })

  it('goes below zero when more came back than was sold', () => {
    const ticks = axisTicks([5_000_000, -2_000_000])
    expect(ticks[0]).toBeLessThanOrEqual(-2_000_000)
    expect(ticks).toContain(0)
    expect(ticks.at(-1)).toBeGreaterThanOrEqual(5_000_000)
  })

  it('is only zero without amounts', () => {
    expect(axisTicks([])).toEqual([0])
    expect(axisTicks([0, 0])).toEqual([0])
  })
})

it('shortens amounts', () => {
  expect(compactCop(0)).toBe('$ 0')
  expect(compactCop(50_000)).toBe('$ 500')
  expect(compactCop(90_000_000)).toBe('$ 900 mil')
  expect(compactCop(120_000_000)).toBe('$ 1,2 M')
  expect(compactCop(-3_000_000)).toBe('-$ 30 mil')
})

it('shows whole pesos', () => {
  expect(wholeCop(2_513_865)).toBe('$ 25.139')
  expect(wholeCop(-2_513_865)).toBe('-$ 25.139')
  expect(wholeCop(-20)).toBe('$ 0')
  // Half a peso rounds away from zero on both sides.
  expect(wholeCop(2_513_850)).toBe('$ 25.139')
  expect(wholeCop(-2_513_850)).toBe('-$ 25.139')
  expect(wholeCop(-50)).toBe('-$ 1')
  expect(wholeCop(-49)).toBe('$ 0')
})

it('spreads the labels of an axis', () => {
  expect(labelIndexes(3, 6)).toEqual([0, 1, 2])
  expect(labelIndexes(30, 4)).toEqual([0, 8, 16, 24])
  expect(labelIndexes(12, 13)).toHaveLength(12)
  expect(labelIndexes(0, 4)).toEqual([])
})

it('has a margin only over income', () => {
  expect(margin(31, 100)).toBe('31 %')
  expect(margin(-7, 100)).toBe('-7 %')
  expect(margin(5, 0)).toBeNull()
  expect(margin(5, -10)).toBeNull()
})

it('writes stock with its unit', () => {
  expect(stockLabel('1240.000', 'unit')).toBe('1.240 und')
  expect(stockLabel('-3.500', 'kg')).toBe('−3,5 kg')
})
