import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { ReprintButton } from '@/components/sales/receipt-sheet'
import { ReturnsSummary } from '@/components/sales/return-fields'
import type { Sale } from '@/lib/receipt'
import { returnStatus, type SaleReturns } from '@/lib/returns'

type Return = SaleReturns['returns'][number]

const items = [
  {
    id: 'soap',
    product_name: 'Jabón',
    presentation_name: 'Unidad',
    conversion_factor: '1.000',
  },
  {
    id: 'pills',
    product_name: 'Acetaminofén',
    presentation_name: 'Caja',
    conversion_factor: '10.000',
  },
] as Sale['items']

const returned = {
  id: 'return',
  kind: 'return',
  created_at: '2026-12-30T01:05:00Z',
  created_by_name: 'Ana Pérez',
  authorized_by_name: 'Luis Gómez',
  reason: 'Llegó dañado',
  refunds: [{ method: 'cash', amount_cents: 500_000 }],
  items: [
    {
      allocation_id: 'a',
      sale_item_id: 'soap',
      base_quantity: '2.000',
      destination: 'restock',
    },
    {
      allocation_id: 'b',
      sale_item_id: 'pills',
      base_quantity: '3.000',
      destination: 'writeoff',
    },
  ],
} as Return

const text = (returns: Return[]) =>
  renderToStaticMarkup(<ReturnsSummary returns={returns} items={items} />)
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')

describe('return history', () => {
  it('tells when, what, where it went, how much, why and who', () => {
    const history = text([returned])
    for (const expected of [
      '29/12/2026',
      '8:05',
      'Jabón 2 Unidad Reingresó a stock',
      'Acetaminofén 3 unidades sueltas Merma / dañado',
      'Efectivo $ 5.000',
      'Motivo: Llegó dañado',
      'Registró Ana Pérez , aprobó Luis Gómez',
    ]) {
      expect(history.replace('Pérez,', 'Pérez ,')).toContain(expected)
    }
  })

  it('knows a voided sale from one with returns', () => {
    const voided: Return = { ...returned, kind: 'void' }
    expect(returnStatus([])).toBe('none')
    expect(returnStatus([returned])).toBe('partial')
    expect(returnStatus([voided])).toBe('voided')
    expect(text([voided])).toContain('Venta anulada')
  })
})

describe('ReprintButton', () => {
  const loaded = { data: {}, isError: false, isFetching: false }
  const disabled = (returns: Partial<typeof loaded> | { data: undefined }) =>
    renderToStaticMarkup(
      <ReprintButton
        returns={{ ...loaded, ...returns }}
        disabled={false}
        onClick={() => {}}
      />,
    ).includes(' disabled=""')

  it('prints once the returns are known', () => {
    expect(disabled({})).toBe(false)
  })

  it.each([
    { data: undefined, isFetching: true },
    { data: undefined, isError: true },
    { isFetching: true },
    { isError: true },
  ])('waits while the returns are unknown: %o', (returns) => {
    expect(disabled(returns)).toBe(true)
  })
})
