import { apiClient } from '@/api/client'
import type { CatalogResponse } from '@/lib/pos-catalog-db'
import type { SalePayload } from '@/lib/pos-cart-store'
import type { Sale } from '@/lib/receipt'
import { toHttpError } from '@/providers/data-provider'

// Longer than the server takes to answer; after it, the outcome is unknown.
const SALE_TIMEOUT_MS = 20_000

export async function getPosCatalog(
  etag: string | null,
): Promise<CatalogResponse> {
  const { data, error, response } = await apiClient.GET('/pos/catalog', {
    params: { header: etag ? { 'If-None-Match': etag } : {} },
    cache: 'no-store',
  })
  if (response.status === 304) return { status: 304 }
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar el catálogo.')
  }
  return {
    status: 200,
    etag: response.headers.get('ETag') ?? '',
    generatedAt: data.generated_at,
    taxRegime: data.tax_regime,
    items: data.items,
  }
}

export async function postSale(body: SalePayload): Promise<Sale> {
  const { data, error, response } = await apiClient.POST('/sales', {
    body,
    signal: AbortSignal.timeout(SALE_TIMEOUT_MS),
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos registrar la venta.')
  }
  return data
}
