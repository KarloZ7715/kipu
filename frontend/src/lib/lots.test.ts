import { describe, expect, it } from 'vitest'
import {
  alertsBadge,
  assignmentCounter,
  batchDaysLeft,
  daysUntil,
  expiryDayCopy,
  hasLotsModule,
  lotStatus,
  lotTrackingRefusal,
  parseExpiringWindow,
  remainingMilli,
  resolveAlertsTab,
  splitLots,
  unassignedStock,
  validateLotRows,
} from '@/lib/lots'

const row = (
  key: string,
  lotCode: string,
  expiresOn: string,
  quantity: string,
) => ({ key, lotCode, expiresOn, quantity })

const batch = (
  batch_id: string | null,
  quantity: string,
  location_id = 'main',
) => ({
  batch_id,
  expires_on: '2027-01-01',
  is_expired: false,
  location_id,
  location_name: location_id,
  lot_code: batch_id,
  quantity,
  stock_version: null,
})

describe('days and status', () => {
  it('counts calendar days across months and years', () => {
    expect(daysUntil('2027-01-22', '2026-12-29')).toBe(24)
    expect(daysUntil('2026-11-30', '2026-12-29')).toBe(-29)
  })

  it('words how far away a date is', () => {
    expect([-29, -1, 0, 1, 24].map(expiryDayCopy)).toEqual([
      'Hace 29 días',
      'Hace 1 día',
      'Vence hoy',
      'Vence mañana',
      'Quedan 24 días',
    ])
  })

  it('never contradicts the server about whether a lot expired', () => {
    // A browser whose clock is a day off.
    const lot = { expires_on: '2026-12-29' }
    expect(batchDaysLeft({ ...lot, is_expired: true }, '2026-12-29')).toBe(-1)
    expect(batchDaysLeft({ ...lot, is_expired: false }, '2026-12-30')).toBe(0)
  })

  it('flags lots up to 90 days away and nothing further', () => {
    expect(lotStatus(true, -5)).toBe('expired')
    expect(lotStatus(false, 0)).toBe('soon')
    expect(lotStatus(false, 90)).toBe('soon')
    expect(lotStatus(false, 91)).toBeNull()
  })
})

describe('stock alerts', () => {
  const counts = (negative_count: number, expired_count: number) => ({
    negative_count,
    expired_count,
  })

  it('adds negative balances and expired lots in the badge', () => {
    expect(alertsBadge(2, 3)).toEqual({
      count: 5,
      label: '2 en negativo y 3 lotes vencidos',
    })
    expect(alertsBadge(0, 1)).toEqual({ count: 1, label: '1 lote vencido' })
    expect(alertsBadge(2, 0).label).toBe('2 en negativo')
    expect(alertsBadge(0, 0).count).toBe(0)
  })

  it('opens on what is most urgent when the address names no tab', () => {
    expect(resolveAlertsTab(null, counts(1, 4), true)).toBe('negativo')
    expect(resolveAlertsTab(null, counts(0, 4), true)).toBe('vencer')
    expect(resolveAlertsTab(null, counts(0, 0), true)).toBe('negativo')
    expect(resolveAlertsTab(null, counts(0, 4), false)).toBe('negativo')
    expect(resolveAlertsTab(null, undefined, true)).toBeNull()
  })

  it('follows the address, without a lots tab for a business without lots', () => {
    expect(resolveAlertsTab('bajo', counts(3, 3), true)).toBe('bajo')
    expect(resolveAlertsTab('vencer', undefined, true)).toBe('vencer')
    expect(resolveAlertsTab('vencer', undefined, false)).toBeNull()
    expect(resolveAlertsTab('vencer', counts(0, 0), false)).toBe('negativo')
    // When the lots module was turned off while expired stock remains, the
    // caller passes showExpiring = true once counts arrive.
    expect(resolveAlertsTab('vencer', counts(0, 2), true)).toBe('vencer')
    expect(resolveAlertsTab(null, counts(0, 2), true)).toBe('vencer')
  })

  it('looks 90 days ahead unless the address says otherwise', () => {
    expect(parseExpiringWindow(null).days).toBe(90)
    expect(parseExpiringWindow('180').label).toBe('6 meses')
    expect(parseExpiringWindow('7').days).toBe(90)
  })

  it('knows the lots module', () => {
    expect(hasLotsModule({ enabled_modules: ['lots'] })).toBe(true)
    expect(hasLotsModule({ enabled_modules: [] })).toBe(false)
    expect(hasLotsModule(undefined)).toBe(false)
  })
})

describe('lots of a product', () => {
  it('separates the lots that ran out everywhere', () => {
    const lots = splitLots([
      batch('a', '2.000'),
      batch('a', '0.000', 'other'),
      batch('b', '0.000'),
      batch('b', '0.000', 'other'),
      batch('c', '1.500'),
    ])
    expect(lots.stocked.map((b) => b.batch_id)).toEqual(['a', 'c'])
    expect(lots.depleted.map((b) => b.batch_id)).toEqual(['b'])
    expect(lots.lotCount).toBe(2)
    expect(lots.totalMilli).toBe(3_500n)
  })

  it('assigns only the stock without a lot', () => {
    expect(
      unassignedStock([
        batch('old', '0.000'),
        batch(null, '40.000'),
        batch(null, '0.000', 'empty'),
        batch(null, '-3.000', 'other'),
      ]).map((s) => [s.locationId, s.milli]),
    ).toEqual([
      ['main', 40_000n],
      ['other', -3_000n],
    ])
  })
})

describe('assigning stock to lots', () => {
  it('says what is missing, left over, or done', () => {
    const rows = [row('1', 'A', '2027-01-01', '24')]
    expect(assignmentCounter(rows, 40_000n, 'und')).toEqual({
      done: false,
      text: 'Faltan 16 und por asignar',
    })
    expect(assignmentCounter(rows, 20_000n, 'und').text).toBe('Sobran 4 und')
    expect(assignmentCounter(rows, 24_000n, 'und')).toEqual({
      done: true,
      text: 'Asignadas 24 de 24 und ✓',
    })
    expect(remainingMilli(rows, 40_000n)).toBe(16_000n)
    expect(remainingMilli(rows, 1_000n)).toBe(0n)
  })

  it('accepts an expired date', () => {
    expect(validateLotRows([row('1', 'l-1', '2020-01-01', '2,5')])).toEqual({})
  })

  it('asks for every field', () => {
    expect(Object.keys(validateLotRows([row('1', ' ', '', '0')])['1'])).toEqual([
      'lotCode',
      'expiresOn',
      'quantity',
    ])
  })

  it('rejects one lot code with two dates', () => {
    const errors = validateLotRows([
      row('1', 'a1', '2027-01-01', '1'),
      row('2', ' A1 ', '2027-02-01', '1'),
    ])
    expect(errors['1']).toBeUndefined()
    expect(errors['2'].expiresOn).toContain('A1')
  })
})

describe('why lot tracking was refused', () => {
  const at = (location: string, value?: unknown) => ({ location, value })
  const stock = (quantity: string) =>
    at('body.assignments', { location_id: 'x', quantity })

  it('reads the shape of each answer', () => {
    expect(lotTrackingRefusal(409, [stock('30.000'), stock('8.000')])).toEqual({
      kind: 'stock_changed',
      totalMilli: 38_000n,
    })
    expect(lotTrackingRefusal(409, [at('body.assignments')])).toEqual({
      kind: 'stock_changed',
      totalMilli: 0n,
    })
    expect(lotTrackingRefusal(409, [stock('-3.000')])).toEqual({
      kind: 'negative',
      totalMilli: -3_000n,
    })
    expect(
      lotTrackingRefusal(409, [
        at('body.assignments', { lot_code: 'A1', expires_on: '2027-03-31' }),
      ]),
    ).toEqual({
      kind: 'lot_conflict',
      lotCode: 'A1',
      expiresOn: '2027-03-31',
    })
    expect(lotTrackingRefusal(409, [at('body.requires_lot')]).kind).toBe(
      'stock_in_lots',
    )
    expect(lotTrackingRefusal(409, []).kind).toBe('busy')
    expect(lotTrackingRefusal(403, []).kind).toBe('forbidden')
    expect(lotTrackingRefusal(422, []).kind).toBe('other')
  })
})
