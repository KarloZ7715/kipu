import { describe, expect, it } from 'vitest'
import type { Sale } from '@/lib/receipt'
import {
  buildRefunds,
  defaultRefundMethod,
  quantityError,
  type ReturnableStock,
  refundMethods,
  returnEverything,
  returnItems,
  returnKind,
} from '@/lib/returns'

const lot = (fields: Partial<ReturnableStock>): ReturnableStock => ({
  allocation_id: 'a',
  sale_item_id: 'line',
  lot_code: null,
  expires_on: null,
  expired: false,
  sold: '3.000',
  returned: '1.000',
  remaining: '2.000',
  ...fields,
})
const entry = (quantity: string, destination = 'restock' as const) => ({
  quantity,
  destination,
})

describe('quantities', () => {
  it('accepts up to what is left, with a decimal comma', () => {
    expect(quantityError(lot({}), entry('2'))).toBeNull()
    expect(quantityError(lot({}), entry('0,5'))).toBeNull()
    expect(quantityError(lot({}), entry(' '))).toBeNull()
    expect(quantityError(lot({}), entry('2,001'))).toBe(
      'Solo quedan 2 por devolver.',
    )
    expect(quantityError(lot({}), entry('dos'))).toContain('Escribe')
  })

  it('sends only what comes back, and writes expired stock off', () => {
    const stock = [
      lot({}),
      lot({ allocation_id: 'b' }),
      lot({ allocation_id: 'c', expired: true }),
      lot({ allocation_id: 'd' }),
    ]
    expect(
      returnItems(stock, { a: entry('1,5'), c: entry('1'), d: entry('0') }),
    ).toEqual([
      { allocation_id: 'a', quantity: '1.500', destination: 'restock' },
      { allocation_id: 'c', quantity: '1.000', destination: 'writeoff' },
    ])
    expect(returnItems(stock, { a: entry('9') })).toBeNull()
    expect(returnItems(stock, {})).toEqual([])
  })

  it('fills in everything that is left, also over a thousand', () => {
    const stock = [lot({ remaining: '1234.500' }), lot({ allocation_id: 'b' })]
    const all = returnEverything(stock, {
      b: { quantity: '1', destination: 'writeoff' },
    })
    expect(all).toEqual({
      a: { quantity: '1234,5', destination: 'restock' },
      b: { quantity: '2', destination: 'writeoff' },
    })
    expect(returnItems(stock, all)?.[0].quantity).toBe('1234.500')
  })
})

describe('returnKind', () => {
  const fresh = lot({ returned: '0.000', remaining: '3.000' })
  const all = [
    { allocation_id: 'a', quantity: '3.000', destination: 'restock' as const },
  ]

  it('voids a sale that comes back whole and at once', () => {
    expect(returnKind({ stock: [fresh], returns: [] }, all)).toBe('void')
  })

  it('is a return when something stays or already came back', () => {
    const two = [{ ...all[0], quantity: '2.000' }]
    expect(returnKind({ stock: [fresh], returns: [] }, two)).toBe('return')
    const other = { ...fresh, allocation_id: 'b' }
    expect(returnKind({ stock: [fresh, other], returns: [] }, all)).toBe(
      'return',
    )
    const earlier = [{}] as Parameters<typeof returnKind>[0]['returns']
    expect(returnKind({ stock: [fresh], returns: earlier }, all)).toBe('return')
  })
})

describe('refunds', () => {
  const due = { on_account_cents: 0, money_cents: 760_837, cash_cents: 760_000 }

  it('rounds only cash, which has no reference', () => {
    expect(buildRefunds(due, 'cash', 'M1')).toEqual([
      { method: 'cash', amount_cents: 760_000 },
    ])
    expect(buildRefunds(due, 'nequi', ' M1 ')).toEqual([
      { method: 'nequi', amount_cents: 760_837, reference_code: 'M1' },
    ])
    expect(buildRefunds(due, 'nequi', ' ')).toEqual([
      { method: 'nequi', amount_cents: 760_837 },
    ])
  })

  it('lowers the debt first and sends no empty refund', () => {
    const debt = { on_account_cents: 5_000, money_cents: 0, cash_cents: 0 }
    expect(buildRefunds(debt, 'cash', '')).toEqual([
      { method: 'on_account', amount_cents: 5_000 },
    ])
    expect(buildRefunds({ ...debt, on_account_cents: 0 }, 'cash', '')).toEqual(
      [],
    )
  })

  it('suggests how the customer paid most, never debt', () => {
    const sale = (customer: string | null, ...methods: string[]) =>
      ({
        customer_id: customer,
        payments: methods.map((method, i) => ({
          method,
          amount_cents: 100 * (i + 1),
        })),
      }) as unknown as Sale
    expect(defaultRefundMethod(sale(null, 'cash', 'nequi'))).toBe('nequi')
    expect(defaultRefundMethod(sale('c', 'nequi', 'on_account'))).toBe('nequi')
    expect(defaultRefundMethod(sale(null))).toBe('cash')
    expect(refundMethods(sale(null))).not.toContain('store_credit')
    expect(refundMethods(sale('c'))).toContain('store_credit')
  })

  it('offers no store credit to a suppressed customer', () => {
    const sale = {
      customer_id: 'c',
      buyer_suppressed: true,
      payments: [{ method: 'store_credit', amount_cents: 100 }],
    } as unknown as Sale
    expect(refundMethods(sale)).not.toContain('store_credit')
    expect(defaultRefundMethod(sale)).toBe('cash')
  })
})
