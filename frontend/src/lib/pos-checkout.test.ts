import { describe, expect, it } from 'vitest'
import { buildCatalogIndex, type CatalogItem } from '@/lib/pos-catalog-db'
import {
  addItem,
  buildSale,
  lineName,
  parseSaleQuantity,
  patchLine,
  priceCart,
  stepQuantity,
  switchPresentation,
} from '@/lib/pos-cart'
import { newCart } from '@/lib/pos-cart-store'
import { INITIAL_PAYMENT, planPayment } from '@/lib/pos-payments'
import {
  billSuggestions,
  mapSaleError,
  type SaleLineRef,
} from '@/lib/pos-checkout'

const pesos = (n: number) => BigInt(n) * 100n

describe('billSuggestions', () => {
  it.each([
    [25_500, [30_000, 40_000, 50_000]],
    [8_000, [10_000, 20_000, 50_000]],
    [45_000, [50_000, 60_000, 100_000]],
    [50_000, [60_000, 100_000]],
    [0, []],
  ])('$ %s', (due, want) => {
    expect(billSuggestions(pesos(due))).toEqual(want.map(pesos))
  })
})

describe('mapSaleError', () => {
  const lines = [
    { productId: 'a', baseUnit: 'unit' as const },
    { productId: 'b', baseUnit: 'kg' as const },
  ]
  const map = (
    location: string,
    value?: unknown,
    { statusCode = 409, detail = '', isManager = true } = {},
  ) =>
    mapSaleError(
      { statusCode, detail, problemErrors: [{ location, value }] },
      { isManager, lines },
    )

  it('reads a changed total and a reused client_sale_id', () => {
    expect(map('body.total_cents', { total_cents: 5000 })).toEqual({
      kind: 'total_changed',
      totalCents: 5000n,
    })
    expect(
      map('body.client_sale_id', { sale_id: 's', sale_number: 4 }),
    ).toEqual({ kind: 'already_paid', saleId: 's', saleNumber: 4 })
  })

  it('points at the line by its index or product', () => {
    expect(map('body.items[1].presentation_id')).toMatchObject({
      kind: 'line',
      index: 1,
    })
    expect(
      map('body.items', {
        product_id: 'b',
        available: '1.500',
        requested: '2.000',
      }),
    ).toMatchObject({
      index: 1,
      message: 'No hay suficientes existencias: quedan 1,5 kg.',
      actions: [],
    })
  })

  it('says what to do with expired stock, by role', () => {
    const value = {
      product_id: 'a',
      available: '0.000',
      requested: '1.000',
      expired_quantity: '4.000',
    }
    expect(map('body.items', value)).toMatchObject({
      index: 0,
      message: 'Hay 4 unidades, pero están vencidas. Dalas de baja.',
      actions: [{ type: 'write_off', productId: 'a' }],
    })
    expect(map('body.items', value, { isManager: false })).toMatchObject({
      message:
        'Hay 4 unidades, pero están vencidas. Avísale a un administrador.',
      actions: [{ type: 'remove' }],
    })
  })

  it.each([
    // 30 base units make 3 presentations of 10.
    [10_000n, [{ type: 'keep', quantityRaw: '3' }]],
    // They do not make a whole number of presentations of 12.
    [12_000n, []],
  ])('offers what can still be sold, factor %s', (factorMilli, keep) => {
    const failure = mapSaleError(
      {
        statusCode: 409,
        problemErrors: [
          {
            location: 'body.items',
            value: {
              product_id: 'a',
              available: '30.000',
              requested: '50.000',
              expired_quantity: '8.000',
            },
          },
        ],
      },
      {
        isManager: true,
        lines: [
          {
            productId: 'a',
            baseUnit: 'unit',
            factorMilli,
            baseMilli: 50_000n,
          },
        ],
      },
    )
    expect(failure).toEqual({
      kind: 'line',
      index: 0,
      message: 'Solo puedes vender 30 unidades. Otras 8 están vencidas.',
      actions: [...keep, { type: 'write_off', productId: 'a' }],
    })
  })

  it('finds the failing line among those of one product', () => {
    const split = [
      { productId: 'a', baseUnit: 'unit' as const, pickedMilli: [8000n] },
      { productId: 'a', baseUnit: 'unit' as const, baseMilli: 5000n },
    ]
    const short = (value: object) =>
      mapSaleError(
        {
          statusCode: 409,
          problemErrors: [{ location: 'body.items', value }],
        },
        { isManager: false, lines: split },
      )
    expect(
      short({
        product_id: 'a',
        available: '1.000',
        requested: '5.000',
        expired_quantity: '2.000',
      }),
    ).toMatchObject({ index: 1, actions: [{ type: 'remove' }] })
    expect(
      short({ product_id: 'a', available: '3.000', requested: '8.000' }),
    ).toMatchObject({
      index: 0,
      message: 'En el lote elegido solo quedan 3 unidades.',
      actions: [{ type: 'auto_lot' }],
    })
  })

  describe('names the line and lot the server names', () => {
    const short = (
      location: string,
      value: object,
      sent: SaleLineRef[],
    ) =>
      mapSaleError(
        {
          statusCode: 409,
          problemErrors: [
            { location, value: { product_id: 'a', ...value } },
          ],
        },
        { isManager: true, lines: sent },
      )

    it('when two lines pick the same lot and the second does not fit', () => {
      const line = {
        productId: 'a',
        baseUnit: 'unit' as const,
        pickedMilli: [3000n],
      }
      expect(
        short(
          'body.items[1].picks[0].batch_id',
          { batch_id: 'l', available: '2.000', requested: '3.000' },
          [line, line],
        ),
      ).toMatchObject({
        index: 1,
        message: 'En el lote elegido solo quedan 2 unidades.',
        actions: [{ type: 'auto_lot' }],
      })
    })

    it('when a depleted pick is as large as an automatic line', () => {
      expect(
        short(
          'body.items[0].picks[0].batch_id',
          { batch_id: 'l', available: '0.000', requested: '4.000' },
          [
            { productId: 'a', baseUnit: 'unit', pickedMilli: [4000n] },
            { productId: 'a', baseUnit: 'unit', baseMilli: 4000n },
          ],
        ),
      ).toMatchObject({ index: 0, actions: [{ type: 'auto_lot' }] })
    })
  })

  it('offers the automatic lot when a picked one expired', () => {
    expect(map('body.items[1].picks[0].batch_id')).toEqual({
      kind: 'line',
      index: 1,
      message: 'Ese lote ya venció. Elige otro lote o usa Lote auto.',
      actions: [{ type: 'auto_lot' }],
    })
  })

  it('recognizes a closed session', () => {
    expect(map('', undefined, { detail: 'cash session is closed' })).toEqual({
      kind: 'session_closed',
    })
  })
})

describe('cart pricing', () => {
  const item = (patch: Partial<CatalogItem> = {}): CatalogItem => ({
    presentation_id: '1',
    product_id: 'p',
    product_name: 'Arroz',
    presentation_name: 'Libra',
    barcode: null,
    base_unit: 'unit',
    conversion_factor: '1.000',
    sale_price_cents: 1_003_000,
    price_includes_tax: true,
    tax_type: 'excluido',
    tax_rate: '0.00',
    is_medicine: false,
    requires_lot: false,
    presentation_is_active: true,
    product_is_active: true,
    sellable: true,
    ...patch,
  })

  it('counts repeats and builds the cash body', () => {
    const rice = item()
    let cart = addItem(newCart(), rice)!.cart
    cart = addItem(cart, rice)!.cart
    cart = stepQuantity(cart, cart.lines[0].key, -1)
    cart = stepQuantity(cart, cart.lines[0].key, -1)
    expect(cart.lines).toHaveLength(1)
    expect(cart.lines[0].quantityRaw).toBe('1')

    const priced = priceCart(cart, buildCatalogIndex([rice]), 'no_responsable')
    expect(priced.chargeable).toBe(true)
    const total = priced.totals!.totalCents
    const plan = planPayment(total, {
      ...INITIAL_PAYMENT,
      receivedRaw: '20.000',
    })
    expect(buildSale(cart, 's', total, plan.payments!)).toEqual({
      client_sale_id: cart.clientSaleId,
      session_id: 's',
      total_cents: 1_003_000,
      items: [{ presentation_id: '1', quantity: '1.000' }],
      payments: [
        { method: 'cash', amount_cents: 1_005_000, tendered_cents: 2_000_000 },
      ],
    })
  })

  it('asks for the weight of a bulk product before charging', () => {
    const cheese = item({ base_unit: 'kg' })
    const added = addItem(newCart(), cheese)!
    expect(added.editQuantity).toBe(true)
    const priced = priceCart(
      added.cart,
      buildCatalogIndex([cheese]),
      'responsable_iva',
    )
    expect(priced.chargeable).toBe(false)
    expect(priced.lines[0].error).toBe('Escribe la cantidad.')
    expect(parseSaleQuantity('0.375')).toBe(375n)
    expect(parseSaleQuantity('1,5')).toBe(1500n)
    expect(parseSaleQuantity('1.000')).toBeNull()
    expect(parseSaleQuantity('0')).toBeNull()
  })

  it('keeps the name of a withdrawn presentation and offers the others', () => {
    const pound = item()
    const kilo = item({ presentation_id: '2', presentation_name: 'Kilo' })
    const { cart } = addItem(newCart(), pound)!

    const alone = priceCart(cart, buildCatalogIndex([]), 'no_responsable')
    expect(lineName(alone.lines[0])).toBe('Arroz')
    expect(alone.lines[0].line.presentationName).toBe('Libra')
    expect(alone.lines[0].error).toBe('Ya no está a la venta. Quítalo.')

    const index = buildCatalogIndex([kilo])
    const priced = priceCart(cart, index, 'no_responsable')
    expect(priced.chargeable).toBe(false)
    expect(priced.lines[0].error).toBe(
      'Ya no está a la venta. Cambia la presentación o quítalo.',
    )
    const swapped = switchPresentation(cart, cart.lines[0].key, kilo)
    expect(swapped.lines[0].presentationName).toBe('Kilo')
    expect(priceCart(swapped, index, 'no_responsable').chargeable).toBe(true)
  })

  it('tells a dot used as a decimal mark from an empty quantity', () => {
    const cheese = item({ base_unit: 'kg' })
    const added = addItem(newCart(), cheese)!
    const cart = patchLine(added.cart, added.key, { quantityRaw: '2.250' })
    const priced = priceCart(
      cart,
      buildCatalogIndex([cheese]),
      'no_responsable',
    )
    expect(priced.lines[0].error).toBe(
      'Cantidad no válida. Usa coma para decimales (ej. 2,25).',
    )
  })
})
