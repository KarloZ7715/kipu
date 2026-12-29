import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { EmptySalesIllustration } from '@/components/brand/sales-illustrations'
import { NoMatchPurchasesIllustration } from '@/components/purchasing/purchasing-illustrations'
import { SaleLoadError } from '@/components/sales/receipt-sheet'
import { SalesEmpty } from '@/pages/sales/sales-page'

const nothing = () => {}
const emptySales = renderToStaticMarkup(<EmptySalesIllustration />)
const noMatch = renderToStaticMarkup(<NoMatchPurchasesIllustration />)

function empty(props: Partial<Parameters<typeof SalesEmpty>[0]> = {}) {
  return renderToStaticMarkup(
    <SalesEmpty
      cashier={false}
      filtered={false}
      pastEnd={false}
      onClear={nothing}
      onFirstPage={nothing}
      {...props}
    />,
  )
}

describe('SalesEmpty', () => {
  it('draws the printer only when there are no sales at all', () => {
    const html = empty()
    expect(html).toContain(emptySales)
    expect(html).toContain('Todavía no hay ventas')
    expect(html).not.toContain('<button')
  })

  it('offers to clear the filters that found nothing', () => {
    const html = empty({ filtered: true })
    expect(html).toContain(noMatch)
    expect(html).not.toContain(emptySales)
    expect(html).toContain('No encontramos esas ventas')
    expect(html).toContain('Limpiar filtros')
  })

  it('tells a cashier that only their own sales count', () => {
    expect(empty({ cashier: true })).toContain(
      'Todavía no tienes ventas registradas',
    )
  })

  it('leads back to the first page from one past the end', () => {
    const html = empty({ pastEnd: true, filtered: true })
    expect(html).toContain('Ir a la primera página')
    expect(html).not.toContain('otro rango de fechas')
  })
})

describe('SaleLoadError', () => {
  const load = (error: unknown) =>
    renderToStaticMarkup(<SaleLoadError error={error} onRetry={nothing} />)

  it('does not offer to retry a sale that does not exist', () => {
    const html = load({ statusCode: 404 })
    expect(html).toContain('No encontramos esa venta')
    expect(html).not.toContain('Reintentar')
  })

  it.each([{ statusCode: 500 }, new TypeError('Failed to fetch')])(
    'offers to retry after %o',
    (error) => {
      const html = load(error)
      expect(html).toContain('No pudimos cargar la venta')
      expect(html).toContain('Reintentar')
    },
  )
})
