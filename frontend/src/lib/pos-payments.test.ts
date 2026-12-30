import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { EMPTY_BUYER, readBuyer } from '@/lib/pos-buyer'
import { addItem, buildSale, priceCart } from '@/lib/pos-cart'
import {
  addCart,
  holdCart,
  newCart,
  type PosCart,
  type PosCartLine,
  readCart,
} from '@/lib/pos-cart-store'
import { buildCatalogIndex, type CatalogItem } from '@/lib/pos-catalog-db'
import { chargeCart, mapSaleError, type SaleRequest } from '@/lib/pos-checkout'
import { discountFields, discountLabel } from '@/lib/pos-discount'
import { withinDiscountLimit } from '@/lib/pos-math'
import {
  addPaymentRow,
  chooseMethod,
  INITIAL_PAYMENT,
  type PaymentDraft,
  planPayment,
  removePaymentRow,
  setRowMethod,
  splitPayment,
} from '@/lib/pos-payments'
import type { Sale } from '@/lib/receipt'

const pesos = (n: number) => BigInt(n) * 100n

const item = (
  id: string,
  price: number,
  extra: Partial<CatalogItem> = {},
): CatalogItem =>
  ({
    presentation_id: id,
    product_id: `p${id}`,
    product_name: `Producto ${id}`,
    presentation_name: 'Unidad',
    base_unit: 'unit',
    conversion_factor: '1.000',
    sale_price_cents: price * 100,
    tax_type: 'iva_19',
    tax_rate: '19.00',
    price_includes_tax: true,
    sellable: true,
    ...extra,
  }) as CatalogItem

// S2: acetaminophen, dog food by weight, and toothpaste.
const catalog = buildCatalogIndex([
  item('a', 3_500, { tax_type: 'excluido', tax_rate: '0.00' }),
  item('b', 12_000),
  item('c', 8_950),
])

const line = (
  id: string,
  quantityRaw: string,
  discount: PosCartLine['discount'] = null,
): PosCartLine => ({
  key: id,
  presentationId: id,
  productId: `p${id}`,
  quantityRaw,
  discount,
  picks: null,
  seenPriceCents: 0,
})

const tenPercent = { kind: 'percent' as const, raw: '10' }

const s2 = (): PosCart => ({
  ...newCart(),
  lines: [
    line('a', '2'),
    line('b', '1,2', tenPercent),
    line('c', '2', tenPercent),
  ],
  saleDiscount: { kind: 'fixed', raw: '2.000' },
})

const price = (cart: PosCart) => priceCart(cart, catalog, 'responsable_iva')

/** Rows of a mixed payment; a cash row takes no amount. */
const mixed = (
  rows: [PaymentDraft['rows'][number]['method'], string?][],
  receivedRaw = '',
): PaymentDraft => ({
  mixed: true,
  receivedRaw,
  rows: rows.map(([method, amountRaw = ''], key) => ({
    key,
    method,
    amountRaw,
    reference: '',
  })),
})

describe('discounts', () => {
  it('keeps line and sale discounts together (S2)', () => {
    const priced = price(s2())
    expect(priced.lines.map((l) => l.totals!.lineTotalCents)).toEqual(
      [7_000, 12_960, 16_110].map(pesos),
    )
    expect(priced.beforeSaleDiscountCents).toBe(pesos(36_070))
    expect(priced.totals!.totalCents).toBe(pesos(34_070))
    expect(priced.chargeable).toBe(true)
  })

  it('takes a percentage off the sale after the lines', () => {
    const cart = { ...s2(), saleDiscount: tenPercent }
    expect(price(cart).totals!.totalCents).toBe(pesos(32_463))
  })

  it('drops a leftover sale discount when scanning into an emptied cart', () => {
    const emptied: PosCart = { ...newCart(), lines: [], saleDiscount: tenPercent }
    const next = addItem(emptied, item('a', 3_500))!
    expect(next.cart.saleDiscount).toBeNull()
    const stillThere = addItem(
      { ...next.cart, saleDiscount: tenPercent },
      item('b', 12_000),
    )!
    expect(stillThere.cart.saleDiscount).toEqual(tenPercent)
  })

  it.each([
    [{ kind: 'percent' as const, raw: '101' }],
    [{ kind: 'percent' as const, raw: '7,555' }],
    [{ kind: 'percent' as const, raw: '-5' }],
    [{ kind: 'fixed' as const, raw: '12.50' }],
    [{ kind: 'fixed' as const, raw: '7.001' }],
  ])('blocks the line discount %o', (discount) => {
    const priced = price({ ...newCart(), lines: [line('a', '2', discount)] })
    expect(priced.lines[0].error).not.toBeNull()
    expect(priced.chargeable).toBe(false)
    expect(priced.totals!.totalCents).toBe(pesos(7_000))
  })

  it('never lets the sale discount leave the sale negative', () => {
    const cart = {
      ...s2(),
      saleDiscount: { kind: 'fixed' as const, raw: '36.071' },
    }
    const priced = price(cart)
    expect(priced.saleDiscountError).not.toBeNull()
    expect(priced.chargeable).toBe(false)
    expect(priced.totals!.totalCents).toBe(pesos(36_070))
  })

  it('serializes a percentage and an amount as the API takes them', () => {
    expect(discountFields({ kind: 'percent', raw: '7,5' })).toEqual({
      discount_percent: '7.50',
    })
    expect(discountFields({ kind: 'fixed', raw: '2.000' })).toEqual({
      discount_cents: 200_000,
    })
    expect(discountFields({ kind: 'percent', raw: '0' })).toEqual({})
    expect(discountFields({ kind: 'fixed', raw: '' })).toEqual({})
    expect(discountLabel(tenPercent)).toBe('−10 %')
  })

  it('asks for a supervisor per line, counting the sale discount', () => {
    const within = (cart: PosCart, limit: bigint) => {
      const priced = price(cart)
      return withinDiscountLimit(priced.inputs, priced.totals!, limit)
    }
    const oneLine = (saleDiscount: PosCart['saleDiscount']) => ({
      ...newCart(),
      lines: [line('a', '2', tenPercent)],
      saleDiscount,
    })
    expect(within(oneLine(null), 1_000n)).toBe(true)
    expect(within(oneLine(null), 999n)).toBe(false)
    expect(within(oneLine({ kind: 'percent', raw: '1' }), 1_000n)).toBe(false)
    expect(within(s2(), 0n)).toBe(false)
  })
})

describe('planPayment', () => {
  it('rounds only the cash remainder (S2)', () => {
    const plan = planPayment(
      pesos(34_070),
      mixed([['nequi', '20.000'], ['cash']]),
    )
    expect(plan.remainder).toBe(pesos(14_070))
    expect(plan.payments).toEqual([
      { method: 'nequi', amount_cents: 2_000_000 },
      { method: 'cash', amount_cents: 1_405_000, tendered_cents: 1_405_000 },
    ])
  })

  it('computes the change of a mixed cash remainder', () => {
    const draft = mixed([['cash'], ['nequi', '20.000']], '50.000')
    const plan = planPayment(pesos(34_070), draft)
    expect(plan.change).toBe(pesos(35_950))
    // Digital rows are sent first.
    expect(plan.payments?.map((p) => p.method)).toEqual(['nequi', 'cash'])
  })

  it('charges one digital method the exact total', () => {
    const draft = chooseMethod('debit_card')
    draft.rows[0].reference = ' REF-1 '
    expect(planPayment(pesos(34_070), draft).payments).toEqual([
      {
        method: 'debit_card',
        amount_cents: 3_407_000,
        reference_code: 'REF-1',
      },
    ])
  })

  it('needs all-digital rows to add up exactly', () => {
    const total = pesos(34_070)
    const rows = (second: string) =>
      mixed([
        ['nequi', '20.000'],
        ['bre_b', second],
      ])
    expect(planPayment(total, rows('14.070')).payments).toHaveLength(2)
    expect(planPayment(total, rows('14.050')).payments).toBeNull()
  })

  it.each([
    ['digital over the total', mixed([['nequi', '40.000'], ['cash']])],
    ['a blank amount', mixed([['nequi'], ['cash']])],
    ['a zero amount', mixed([['nequi', '0'], ['cash']])],
    ['cash with nothing left', mixed([['nequi', '34.070'], ['cash']])],
    ['cash handed short', mixed([['nequi', '20.000'], ['cash']], '14.000')],
    ['an unreadable amount', mixed([['nequi', '20.000'], ['cash']], 'x')],
  ])('refuses %s', (_, draft) => {
    const plan = planPayment(pesos(34_070), draft)
    expect(plan.payments).toBeNull()
    expect(plan.error).not.toBeNull()
  })

  it('sends no payments for a $0 sale', () => {
    const cart = {
      ...newCart(),
      lines: [line('a', '1', { kind: 'percent', raw: '100' })],
    }
    const total = price(cart).totals!.totalCents
    expect(total).toBe(0n)
    expect(planPayment(total, INITIAL_PAYMENT).payments).toEqual([])
    expect(planPayment(total, chooseMethod('nequi')).payments).toEqual([])
  })

  it('moves between one method and rows', () => {
    const split = splitPayment(INITIAL_PAYMENT)
    expect(split.rows.map((r) => r.method)).toEqual(['cash', 'nequi'])
    // One cash row at most.
    expect(setRowMethod(split, 1, 'cash')).toBe(split)
    const back = removePaymentRow(split, 1)
    expect(back).toMatchObject({ mixed: false, rows: [{ method: 'cash' }] })

    const digital = setRowMethod(splitPayment(chooseMethod('bre_b')), 1, 'nequi')
    digital.rows[0].amountRaw = '10.000'
    const more = addPaymentRow(digital, planPayment(pesos(34_070), digital))
    expect(more.rows).toHaveLength(3)
    expect(more.rows[2].method).toBe('daviplata')
  })
})

describe('buyer', () => {
  it('is left out while the form is blank', () => {
    expect(readBuyer(EMPTY_BUYER)).toEqual({ buyer: undefined, errors: {} })
  })

  it('needs a number and a name, and a readable email', () => {
    const { buyer, errors } = readBuyer({ ...EMPTY_BUYER, email: 'ana' })
    expect(buyer).toBeUndefined()
    expect(Object.keys(errors).sort()).toEqual(['email', 'idNumber', 'name'])
  })

  it('uses the names of the API', () => {
    const draft = { ...EMPTY_BUYER, idNumber: ' 123 ', name: ' Ana ' }
    expect(readBuyer(draft).buyer).toEqual({
      id_type: 'cc',
      id_number: '123',
      name: 'Ana',
    })
  })
})

describe('charging with a PIN and a buyer', () => {
  beforeEach(() => {
    const store: Record<string, string> = {}
    const storage = Object.create({
      getItem: (key: string) => store[key] ?? null,
      setItem(this: Record<string, string>, key: string, value: string) {
        store[key] = value
        this[key] = value
      },
      removeItem(this: Record<string, string>, key: string) {
        delete store[key]
        delete this[key]
      },
    }) as Storage
    vi.stubGlobal('localStorage', storage)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  const buyer = { id_type: 'cc' as const, id_number: '1', name: 'Ana' }
  const approval = { user_id: 'boss', pin: '493817' }
  const stored = () => {
    const cart = s2()
    addCart('t', cart)
    const body = buildSale(cart, 's', pesos(34_070), [], buyer)
    return { id: cart.clientSaleId, body }
  }

  it('sends the discounts of each line and of the sale', () => {
    const { body } = stored()
    expect(body.discount_cents).toBe(200_000)
    expect(body.items.map((i) => i.discount_percent)).toEqual([
      undefined,
      '10.00',
      '10.00',
    ])
  })

  it('never stores the PIN, and retries the saved body without it', async () => {
    const { id, body } = stored()
    const sent: SaleRequest[] = []
    const offline = async (request: SaleRequest) => {
      sent.push(request)
      expect(JSON.stringify(localStorage)).not.toContain(approval.pin)
      throw new TypeError('offline')
    }
    await chargeCart('t', id, body, offline, approval)
    expect(sent[0]).toEqual({ ...body, approval })
    expect(readCart('t', id)?.attempt).toEqual(body)

    await chargeCart('t', id, null, offline)
    expect(sent[1]).toEqual(body)
    // A held cart cannot take the buyer of an unconfirmed charge with it.
    expect(holdCart('t', id)).toBe(false)
  })

  it('drops the buyer with the attempt once the sale is rejected', async () => {
    const { id, body } = stored()
    await chargeCart('t', id, body, async () => {
      throw { statusCode: 403, detail: 'invalid PIN' }
    })
    expect(holdCart('t', id)).toBe(true)
    expect(JSON.stringify(readCart('t', id))).not.toContain('Ana')
  })

  it('unlocks a retry that asks for a supervisor, and no other 403', async () => {
    const { id, body } = stored()
    const fail = (error: unknown) => async (): Promise<Sale> => {
      throw error
    }
    await chargeCart('t', id, body, fail({ statusCode: 502 }))
    const other = await chargeCart('t', id, null, fail({ statusCode: 403 }))
    expect(other.status).toBe('unconfirmed')
    const asked = await chargeCart(
      't',
      id,
      null,
      fail({ statusCode: 403, detail: 'supervisor approval required' }),
    )
    expect(asked.status).toBe('rejected')
    expect(readCart('t', id)?.attempt).toBeNull()
  })

  it('reads the answers about the PIN', () => {
    const read = (statusCode: number, detail: string) =>
      mapSaleError({ statusCode, detail }, { isManager: false, lines: [] }).kind
    expect(read(403, 'invalid PIN')).toBe('pin')
    expect(read(429, 'too many failed PIN attempts')).toBe('pin')
    expect(read(403, 'supervisor approval required')).toBe('approval_required')
    expect(read(403, 'Insufficient permissions.')).toBe('other')
  })
})
