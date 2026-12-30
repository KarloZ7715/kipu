import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import type { CatalogResponse } from '@/lib/pos-catalog-db'
import type { SalePayload } from '@/lib/pos-cart-store'
import type { Sale } from '@/lib/receipt'
import { toHttpError } from '@/providers/data-provider'

// Longer than the server takes to answer; after it, the outcome is unknown.
const SALE_TIMEOUT_MS = 20_000
const AVAILABILITY_TIMEOUT_MS = 10_000
/** The most products GET /pos/availability takes at once. */
const AVAILABILITY_PAGE = 50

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

export async function getPosAvailability(
  sessionId: string,
  productIds: string[],
): Promise<components['schemas']['POSAvailabilityItemBody'][]> {
  const items: components['schemas']['POSAvailabilityItemBody'][] = []
  for (let at = 0; at < productIds.length; at += AVAILABILITY_PAGE) {
    const { data, error, response } = await apiClient.GET('/pos/availability', {
      params: {
        query: {
          session_id: sessionId,
          product_ids: productIds.slice(at, at + AVAILABILITY_PAGE),
        },
      },
      cache: 'no-store',
      signal: AbortSignal.timeout(AVAILABILITY_TIMEOUT_MS),
    })
    if (!response.ok || !data) {
      throw toHttpError(
        response.status,
        error,
        'No pudimos revisar las existencias.',
      )
    }
    items.push(...data.items)
  }
  return items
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
