import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HeldSalesWarning } from '@/components/cash/held-sales-warning'
import { priceCart } from '@/lib/pos-cart'
import {
  addCart,
  countHeldSales,
  createCartLocks,
  discardCart,
  holdCart,
  listWaitingCarts,
  markPaid,
  newCart,
  type PosCart,
  type PosCartLine,
  readCart,
  renameCart,
  type SalePayload,
  switchCart,
  unholdCart,
  writeActiveCartId,
} from '@/lib/pos-cart-store'
import { buildCatalogIndex, type CatalogItem } from '@/lib/pos-catalog-db'
import {
  type Availability,
  buildResumeChanges,
  markPricesSeen,
} from '@/lib/pos-resume'

function memoryStorage(): Storage {
  return Object.create({
    getItem(this: Record<string, string>, key: string) {
      return this[key] ?? null
    },
    setItem(this: Record<string, string>, key: string, value: string) {
      this[key] = value
    },
    removeItem(this: Record<string, string>, key: string) {
      delete this[key]
    },
  }) as Storage
}

beforeEach(() => {
  vi.stubGlobal('localStorage', memoryStorage())
  vi.stubGlobal('sessionStorage', memoryStorage())
  vi.stubGlobal('BroadcastChannel', undefined)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

const line = (patch: Partial<PosCartLine> = {}): PosCartLine => ({
  key: 'k',
  presentationId: 'pres',
  productId: 'prod',
  quantityRaw: '2',
  discount: { kind: 'percent', raw: '10' },
  picks: null,
  seenPriceCents: 420_000,
  productName: 'Leche',
  ...patch,
})

const stored = (patch: Partial<PosCart> = {}) => {
  const cart = { ...newCart(), lines: [line()], ...patch }
  addCart('t1', cart)
  return cart
}

const attempt = { client_sale_id: 'x' } as SalePayload

describe('held carts', () => {
  it('numbers them with the next free label, keeping what was typed', () => {
    const first = stored()
    const second = stored()
    expect(holdCart('t1', first.clientSaleId, new Date(1000))).toBe(true)
    expect(holdCart('t1', second.clientSaleId, new Date(2000))).toBe(true)
    const [a, b] = listWaitingCarts('t1', null)
    expect([a.label, b.label]).toEqual(['En espera 1', 'En espera 2'])
    expect(a).toEqual({
      ...first,
      label: 'En espera 1',
      heldAt: new Date(1000).toISOString(),
    })
    expect(Object.values(localStorage).join()).not.toMatch(/total/i)

    discardCart('t1', first.clientSaleId)
    const third = stored()
    holdCart('t1', third.clientSaleId)
    expect(readCart('t1', third.clientSaleId)?.label).toBe('En espera 1')
  })

  it('does not hold an empty cart or one with a charge in doubt', () => {
    const empty = stored({ lines: [] })
    const charging = stored({ attempt })
    expect(holdCart('t1', empty.clientSaleId)).toBe(false)
    expect(holdCart('t1', charging.clientSaleId)).toBe(false)
  })

  it('renames, resumes with the same ID, and never discards a charge', () => {
    const cart = stored()
    holdCart('t1', cart.clientSaleId)
    renameCart('t1', cart.clientSaleId, `  ${'Señora del perro'.repeat(5)}`)
    expect(readCart('t1', cart.clientSaleId)?.label).toHaveLength(40)
    renameCart('t1', cart.clientSaleId, ' ')
    expect(readCart('t1', cart.clientSaleId)?.label).toBe('En espera 1')

    const back = unholdCart('t1', cart.clientSaleId)
    expect(back).toEqual({ ...cart, label: 'En espera 1' })
    expect(readCart('t1', cart.clientSaleId)).toEqual(back)

    const charging = stored({ attempt })
    expect(discardCart('t1', charging.clientSaleId)).toBe(false)
    expect(readCart('t1', charging.clientSaleId)).not.toBeNull()
    expect(discardCart('t1', cart.clientSaleId)).toBe(true)
    expect(readCart('t1', cart.clientSaleId)).toBeNull()
  })

  it('resumes by holding the cart on screen first', () => {
    const target = stored()
    holdCart('t1', target.clientSaleId)
    const current = stored({ lines: [line({ quantityRaw: '1,5' })] })

    const result = switchCart('t1', current.clientSaleId, target.clientSaleId)
    expect(result).toEqual({
      status: 'switched',
      cart: { ...target, label: 'En espera 1' },
    })
    expect(readCart('t1', current.clientSaleId)).toMatchObject({
      clientSaleId: current.clientSaleId,
      label: 'En espera 2',
      heldAt: expect.any(String),
      lines: current.lines,
    })
  })

  it('drops an empty cart on resume, and never leaves a charge', () => {
    const target = stored()
    const empty = stored({ lines: [] })
    const charging = stored({ attempt })
    const resume = (from: string) =>
      switchCart('t1', from, target.clientSaleId).status
    expect(resume(charging.clientSaleId)).toBe('blocked')
    expect(resume(empty.clientSaleId)).toBe('switched')
    expect(readCart('t1', empty.clientSaleId)).toBeNull()
    markPaid('t1', target.clientSaleId, 1)
    expect(resume(charging.clientSaleId)).toBe('gone')
  })

  it('lists held and unowned carts, and drops them once paid', () => {
    const held = stored()
    holdCart('t1', held.clientSaleId)
    const crashed = stored()
    const busy = stored()
    const active = stored()
    stored({ lines: [] })
    const ids = () =>
      listWaitingCarts(
        't1',
        active.clientSaleId,
        new Set([busy.clientSaleId]),
      ).map((c) => c.clientSaleId)
    expect(ids().sort()).toEqual(
      [held.clientSaleId, crashed.clientSaleId].sort(),
    )
    markPaid('t1', held.clientSaleId, 1)
    expect(ids()).toEqual([crashed.clientSaleId])
  })

  it('counts held, unconfirmed, and other-tab sales but not the un-held active cart', () => {
    const active = stored()
    writeActiveCartId('t1', active.clientSaleId)
    expect(countHeldSales('t1')).toBe(0)

    const held = stored()
    holdCart('t1', held.clientSaleId)
    stored({ attempt, lines: [] })
    stored({ lines: [] })
    expect(countHeldSales('t1')).toBe(2)
    expect(countHeldSales('t2')).toBe(0)
  })

  it('tells which carts a tab holds', async () => {
    const manager = {
      query: async () => ({
        held: [{ name: 'kipu:pos:cart:t1:a' }, { name: 'other' }],
      }),
    } as unknown as LockManager
    expect(await createCartLocks(manager).owned('t1')).toEqual(new Set(['a']))
    expect(await createCartLocks(undefined).owned('t1')).toEqual(new Set())
  })
})

const item = (patch: Partial<CatalogItem> = {}) =>
  ({
    presentation_id: 'pres',
    product_id: 'prod',
    product_name: 'Leche',
    presentation_name: 'Unidad',
    base_unit: 'unit',
    conversion_factor: '1.000',
    sale_price_cents: 420_000,
    tax_type: 'iva_19',
    tax_rate: '19.00',
    price_includes_tax: true,
    sellable: true,
    barcode: null,
    ...patch,
  }) as CatalogItem

const stock = (patch: Partial<Availability> = {}): Availability => ({
  product_id: 'prod',
  is_active: true,
  allow_negative_stock: false,
  sellable_quantity: '2.000',
  expired_quantity: '0.000',
  requires_lot: false,
  lots: [],
  ...patch,
})

describe('changes since a sale was held', () => {
  const cart = { ...newCart(), lines: [line()] }
  const changes = (
    items: CatalogItem[],
    availability: Availability[] = [stock()],
  ) =>
    buildResumeChanges(cart, buildCatalogIndex(items), availability).map((c) =>
      c.replace(/\u00a0/g, ' '),
    )

  it('says nothing about an untouched line', () => {
    expect(changes([item()])).toEqual([])
  })

  it('reports prices that rose or fell', () => {
    expect(changes([item({ sale_price_cents: 450_000 })])).toEqual([
      'Leche, $ 4.200 → $ 4.500.',
    ])
    expect(changes([item({ sale_price_cents: 400_000 })])).toEqual([
      'Leche, $ 4.200 → $ 4.000.',
    ])
  })

  it('flags stock only when it cannot go negative', () => {
    const short = stock({ sellable_quantity: '1.000' })
    expect(changes([item()], [short])).toEqual([
      'Leche no alcanza: solo queda 1.',
    ])
    expect(changes([item()], [stock({ sellable_quantity: '0.000' })])).toEqual([
      'Leche está agotado.',
    ])
    expect(
      changes([item()], [{ ...short, allow_negative_stock: true }]),
    ).toEqual([])
    expect(
      changes(
        [item()],
        [stock({ sellable_quantity: '-3.000', allow_negative_stock: true })],
      ),
    ).toEqual([])
    expect(changes([item()], [stock({ is_active: false })])).toEqual([
      'Leche está agotado.',
    ])
    // Two boxes of ten are twenty base units.
    expect(
      changes(
        [item({ conversion_factor: '10.000' })],
        [stock({ sellable_quantity: '19.000' })],
      ),
    ).toEqual(['Leche no alcanza: solo quedan 19.'])
  })

  it('flags lots chosen by hand that are gone or short', () => {
    const picks = [{ batchId: 'l', lotCode: 'A1', quantityRaw: '2' }]
    const held = { ...newCart(), lines: [line({ picks })] }
    const after = (lots: Availability['lots']) =>
      buildResumeChanges(held, buildCatalogIndex([item()]), [
        stock({ sellable_quantity: '50.000', requires_lot: true, lots }),
      ])
    const lot = (quantity: string) => ({
      batch_id: 'l',
      lot_code: 'A1',
      expires_on: '2027-01-01',
      quantity,
    })
    expect(after([])).toEqual(['Leche: el lote A1 venció o se agotó.'])
    expect(after([lot('1.000')])).toEqual([
      'Leche: el lote A1 ya no alcanza, quedan 1.',
    ])
    expect(after([lot('2.000')])).toEqual([])
  })

  it('flags a withdrawn presentation', () => {
    expect(changes([], [])).toEqual(['Leche ya no está a la venta.'])
  })

  it('reports once, and prices the same before and after holding', () => {
    const index = buildCatalogIndex([item({ sale_price_cents: 450_000 })])
    const sale = stored()
    const before = priceCart(sale, index, 'responsable_iva').totals
    holdCart('t1', sale.clientSaleId)
    const back = unholdCart('t1', sale.clientSaleId)!
    expect(priceCart(back, index, 'responsable_iva').totals).toEqual(before)
    const seen = markPricesSeen(back, index)
    expect(buildResumeChanges(seen, index, [])).toEqual([])
    expect(priceCart(seen, index, 'responsable_iva').totals).toEqual(before)
  })
})

describe('shift-close warning', () => {
  const html = (count: number) =>
    renderToStaticMarkup(
      <HeldSalesWarning count={count} onReview={vi.fn()} onContinue={vi.fn()} />,
    )

  it('counts in singular and plural, and hides without sales', () => {
    expect(html(0)).toBe('')
    expect(html(1)).toContain('Hay 1 venta en espera en este equipo.')
    expect(html(3)).toContain('Hay 3 ventas en espera en este equipo.')
  })
})
