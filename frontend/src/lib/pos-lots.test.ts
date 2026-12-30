import { describe, expect, it } from 'vitest'
import {
  addItem,
  buildSale,
  patchLine,
  priceCart,
  stepQuantity,
  switchPresentation,
} from '@/lib/pos-cart'
import { newCart, type PosCart } from '@/lib/pos-cart-store'
import { buildCatalogIndex, type CatalogItem } from '@/lib/pos-catalog-db'
import {
  baseQtyMilli,
  lotSummary,
  keepQuantityRaw,
  splitLots,
} from '@/lib/pos-lots'

const item = (patch: Partial<CatalogItem> = {}): CatalogItem => ({
  presentation_id: '1',
  product_id: 'p',
  product_name: 'Acetaminofén',
  presentation_name: 'Sobre × 15',
  barcode: null,
  base_unit: 'unit',
  conversion_factor: '15.000',
  sale_price_cents: 350_000,
  price_includes_tax: true,
  tax_type: 'excluido',
  tax_rate: '0.00',
  is_medicine: true,
  requires_lot: true,
  presentation_is_active: true,
  product_is_active: true,
  sellable: true,
  ...patch,
})

const PICKS = [
  { batchId: 'a', lotCode: 'A', quantityRaw: '8' },
  { batchId: 'b', lotCode: 'B', quantityRaw: '7' },
]

function picked(): PosCart {
  const { cart, key } = addItem(newCart(), item())!
  return patchLine(cart, key, { picks: PICKS })
}

describe('lines with lots chosen by hand', () => {
  it('counts a repeated scan on a new automatic line', () => {
    const cart = addItem(picked(), item())!.cart
    expect(cart.lines.map((l) => [l.quantityRaw, l.picks])).toEqual([
      ['1', PICKS],
      ['1', null],
    ])
    expect(addItem(cart, item())!.cart.lines[1].quantityRaw).toBe('2')
  })

  it('drops the picks when the quantity or presentation changes', () => {
    const cart = picked()
    const { key } = cart.lines[0]
    expect(stepQuantity(cart, key, 1).lines[0].picks).toBeNull()
    expect(patchLine(cart, key, { quantityRaw: '3' }).lines[0].picks).toBeNull()
    const other = item({ presentation_id: '2' })
    expect(switchPresentation(cart, key, other).lines[0].picks).toBeNull()
    // Nothing changed, so the choice stays.
    expect(stepQuantity(cart, key, -1).lines[0].picks).toEqual(PICKS)
    expect(patchLine(cart, key, { discount: null }).lines[0].picks).toEqual(
      PICKS,
    )
  })

  it('sends picks in base units, and none for the automatic lot', () => {
    expect(buildSale(picked(), 's', 0n, []).items![0].picks).toEqual([
      { batch_id: 'a', quantity: '8.000' },
      { batch_id: 'b', quantity: '7.000' },
    ])
    const auto = addItem(newCart(), item())!.cart
    expect(buildSale(auto, 's', 0n, []).items![0]).not.toHaveProperty('picks')
  })

  it('does not charge picks that no longer add up', () => {
    const check = (patch: Partial<CatalogItem>) =>
      priceCart(picked(), buildCatalogIndex([item(patch)]), 'no_responsable')
    expect(check({}).chargeable).toBe(true)
    expect(check({ conversion_factor: '10.000' }).lines[0].error).toBe(
      'Vuelve a elegir el lote.',
    )
    expect(check({ requires_lot: false }).chargeable).toBe(false)
  })

  it('names the choice', () => {
    expect(lotSummary(null)).toBe('Lote auto')
    expect(lotSummary([PICKS[0]])).toBe('A')
    expect(lotSummary(PICKS)).toBe('2 lotes')
  })
})

describe('splitLots', () => {
  const split = (a: string, b: string) =>
    splitLots(
      [
        { batchId: 'a', lotCode: 'A', raw: a, availableMilli: 8000n },
        { batchId: 'b', lotCode: 'B', raw: b, availableMilli: 20_000n },
      ],
      15_000n,
    )

  it('accepts lots that add up, leaving out empty ones', () => {
    expect(split('8', '7').picks).toEqual(PICKS)
    expect(split('', '15').picks).toEqual([
      { batchId: 'b', lotCode: 'B', quantityRaw: '15' },
    ])
  })

  it('rejects a short, excessive, or unreadable split', () => {
    expect(split('8', '')).toMatchObject({
      assignedMilli: 8000n,
      picks: null,
      error: null,
    })
    expect(split('8', '8')).toMatchObject({
      picks: null,
      error: 'Asignaste más de lo que vendes.',
    })
    expect(split('9', '6').error).toBe('El lote A no tiene tanto.')
    expect(split('x', '15').picks).toBeNull()
  })

  it('converts presentations to exact base units and back', () => {
    expect(baseQtyMilli(2000n, '10.000')).toBe(20_000n)
    expect(baseQtyMilli(1n, '0.500')).toBeNull()
  })

  it('offers only quantities that can be typed exactly', () => {
    expect(keepQuantityRaw(2500n, 1000n, 'kg')).toBe('2,5')
    expect(keepQuantityRaw(1000n, 3000n, 'kg')).toBeNull()
    expect(keepQuantityRaw(30_000n, 10_000n, 'unit')).toBe('3')
    // Three units are no whole box of ten.
    expect(keepQuantityRaw(3000n, 10_000n, 'unit')).toBeNull()
    expect(keepQuantityRaw(0n, 1000n, 'unit')).toBeNull()
  })
})
