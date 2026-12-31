import { API_URL, apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import type { Period } from '@/lib/reports'
import { toHttpError } from '@/providers/data-provider'

type Schemas = components['schemas']
export type SalesReport = Schemas['SalesReportOutputBody']
export type ProductSales = Schemas['ProductSalesBody']
export type UnsoldProduct = Schemas['UnsoldProductBody']
export type ProductStock = Schemas['ProductStockBody']
export type StockValue = Schemas['StockValueOutputBody']
export type ProductSort = 'quantity' | 'net' | 'profit'

type Paging = { limit: number; offset: number }

function unwrap<T>({
  data,
  error,
  response,
}: {
  data?: T
  error?: Schemas['ErrorModel']
  response: Response
}): T {
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar el reporte.')
  }
  return data
}

const dates = ({ from, to }: Period) => ({ date_from: from, date_to: to })

export async function getSalesReport(period: Period): Promise<SalesReport> {
  return unwrap(
    await apiClient.GET('/reports/sales', { params: { query: dates(period) } }),
  )
}

export async function getProductSales(
  period: Period,
  sort: ProductSort,
  paging: Paging,
) {
  return unwrap(
    await apiClient.GET('/reports/products', {
      params: { query: { ...dates(period), sort, ...paging } },
    }),
  )
}

export async function getUnsoldProducts(period: Period, paging: Paging) {
  return unwrap(
    await apiClient.GET('/reports/unsold-products', {
      params: { query: { ...dates(period), ...paging } },
    }),
  )
}

export async function getStockValue(paging: Paging): Promise<StockValue> {
  return unwrap(
    await apiClient.GET('/reports/stock-value', { params: { query: paging } }),
  )
}

/** Where the whole report downloads from, as a file for a spreadsheet. */
export function reportFileUrl(
  report: 'sales' | 'products' | 'unsold-products' | 'stock-value',
  period?: Period,
  sort?: ProductSort,
): string {
  const query = new URLSearchParams({
    ...(period && dates(period)),
    ...(sort && { sort }),
  }).toString()
  return `${API_URL}/reports/${report}.csv${query && `?${query}`}`
}
