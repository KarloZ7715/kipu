import { describe, expect, it } from 'vitest'
import {
  compareCount,
  comparisonLabel,
  formatMilli,
  needsApproval,
  parseQuantityInput,
  projectStock,
  reasonOptions,
  routeAdjustment,
  stockBalances,
  sumPresentations,
} from '@/lib/stock'

describe('quantities', () => {
  it('parses up to three decimals exactly', () => {
    expect(parseQuantityInput('2,5')).toBe(2_500n)
    expect(parseQuantityInput('0,001')).toBe(1n)
    expect(parseQuantityInput('99999999999,999')).toBe(99_999_999_999_999n)
  })

  it('rejects unreadable, negative and thousands-grouped input', () => {
    for (const raw of ['', '-1', '1,0001', '1.000', 'abc']) {
      expect(parseQuantityInput(raw)).toBeNull()
    }
  })

  it('formats and sends them back', () => {
    expect(formatMilli(-2_500n)).toBe('−2,5')
  })
})

describe('projectStock (Hoy → Queda)', () => {
  it('adds or takes out without rounding', () => {
    expect(projectStock(300n, 'out', 100n).afterMilli).toBe(200n)
    expect(projectStock(100n, 'in', 200n).afterMilli).toBe(300n)
  })

  it('flags taking out more than there is', () => {
    expect(projectStock(1_000n, 'out', 1_000n).exceeds).toBe(false)
    expect(projectStock(1_000n, 'out', 1_001n).exceeds).toBe(true)
    expect(projectStock(-1_000n, 'out', 1n).exceeds).toBe(true)
    expect(projectStock(-1_000n, 'in', 1n).exceeds).toBe(false)
  })
})

const codes = (options: ReturnType<typeof reasonOptions>) =>
  options.filter((o) => !o.disabled).map((o) => o.code)

describe('reasons', () => {
  const plain = { requiresLot: false, isExpired: false }

  it('offers write-offs and adjustments by direction', () => {
    expect(codes(reasonOptions('out', plain))).toEqual([
      'shrinkage',
      'damage',
      'theft',
      'count_error',
      'other',
    ])
    expect(codes(reasonOptions('in', plain))).toEqual(['count_error', 'other'])
  })

  it('offers Vencido only for an expired lot, which leaves no other way', () => {
    expect(
      codes(reasonOptions('out', { requiresLot: true, isExpired: true })),
    ).toEqual(['expired', 'supplier_return', 'theft'])
    expect(
      codes(reasonOptions('out', { requiresLot: true, isExpired: false })),
    ).not.toContain('expired')
  })

  it('offers a return to the supplier only for what leaves a lot', () => {
    const lot = { requiresLot: true, isExpired: false }
    expect(codes(reasonOptions('out', lot))).toContain('supplier_return')
    expect(codes(reasonOptions('in', lot))).not.toContain('supplier_return')
    expect(codes(reasonOptions('out', plain))).not.toContain('supplier_return')
  })

  it('records a return as its own kind of disposal, with approval', () => {
    const route = routeAdjustment('out', 'supplier_return', true)
    expect(route).toEqual({
      endpoint: 'batch-disposals',
      kind: 'supplier_return',
    })
    expect(needsApproval('owner', route)).toBe(true)
  })

  it('routes each reason to its endpoint and type', () => {
    expect(routeAdjustment('out', 'shrinkage', false)).toEqual({
      endpoint: 'adjustments',
      type: 'writeoff',
    })
    expect(routeAdjustment('out', 'count_error', true)).toEqual({
      endpoint: 'adjustments',
      type: 'adjustment_out',
    })
    expect(routeAdjustment('in', 'other', true)).toEqual({
      endpoint: 'adjustments',
      type: 'adjustment_in',
    })
    for (const reason of ['expired', 'shrinkage', 'damage', 'theft'] as const) {
      expect(routeAdjustment('out', reason, true)).toEqual({
        endpoint: 'batch-disposals',
        kind: 'writeoff',
        reasonCode: reason,
      })
    }
  })

  it('asks every role to approve a lot write-off', () => {
    const disposal = routeAdjustment('out', 'damage', true)
    const writeoff = routeAdjustment('out', 'damage', false)
    expect(needsApproval('owner', disposal)).toBe(true)
    expect(needsApproval('owner', writeoff)).toBe(false)
    expect(needsApproval('warehouse', writeoff)).toBe(true)
  })
})

describe('blind count', () => {
  it('says whether it matches, is short or is over', () => {
    expect(comparisonLabel(compareCount(5_000n, 5_000n))).toBe('Cuadra')
    expect(comparisonLabel(compareCount(5_000n, 3_500n))).toBe('Faltan 1,5')
    expect(comparisonLabel(compareCount(-2_000n, 1_000n))).toBe('Sobran 3')
  })

  it('adds presentations in base units', () => {
    const boxes = { factor: '24.000', count: '3' }
    expect(sumPresentations([boxes], '4')).toBe(76_000n)
    expect(sumPresentations([{ factor: '0.500', count: '3' }], '')).toBe(1_500n)
    expect(sumPresentations([{ ...boxes, count: '' }], '')).toBeNull()
    expect(sumPresentations([{ ...boxes, count: 'x' }], '1')).toBeNull()
    expect(sumPresentations([{ factor: '0.001', count: '0,5' }], '')).toBeNull()
  })
})

describe('balances of a product', () => {
  it('reads a product without lots or movements as a zero balance', () => {
    expect(stockBalances({ requires_lot: false, batches: [] })).toMatchObject([
      {
        batch_id: null,
        location_id: '',
        quantity: '0.000',
        stock_version: null,
      },
    ])
  })

  it('drops the empty lots left after lot tracking is turned off', () => {
    const balance = (batch_id: string | null, quantity: string) => ({
      batch_id,
      expires_on: batch_id && '2027-01-01',
      is_expired: false,
      location_id: 'main',
      location_name: 'Principal',
      lot_code: batch_id && 'A1',
      quantity,
      stock_version: null,
    })
    const own = balance(null, '4.000')
    expect(
      stockBalances({
        requires_lot: false,
        batches: [balance('old', '0.000'), own],
      }),
    ).toEqual([own])
    expect(
      stockBalances({
        requires_lot: false,
        batches: [balance('old', '0.000')],
      }),
    ).toMatchObject([{ batch_id: null, quantity: '0.000' }])
  })

  it('leaves a lot-tracked product without lots empty', () => {
    expect(stockBalances({ requires_lot: true, batches: [] })).toEqual([])
  })
})
