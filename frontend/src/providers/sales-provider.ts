import { apiClient } from '@/api/client'
import type { components, operations } from '@/api/schema'
import type { Sale } from '@/lib/receipt'
import { toHttpError } from '@/providers/data-provider'

export type SaleSummary = components['schemas']['SaleSummaryBody']
type SaleFilters = NonNullable<operations['list-sales']['parameters']['query']>

export async function listSales(
  query: SaleFilters,
): Promise<{ items: SaleSummary[]; total: number }> {
  const { data, error, response } = await apiClient.GET('/sales', {
    params: { query },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar las ventas.')
  }
  return data
}

export async function getSale(id: string): Promise<Sale> {
  const { data, error, response } = await apiClient.GET('/sales/{id}', {
    params: { path: { id } },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar la venta.')
  }
  return data
}
