import { apiClient } from '@/api/client'
import type { components, operations } from '@/api/schema'
import type { CreatePurchaseBody } from '@/lib/purchase-draft'
import {
  type LookupResult,
  type ProductDetail,
  toHttpError,
} from '@/providers/data-provider'
import { getPurchaseDetail } from '@/providers/inventory-provider'

export type Supplier = components['schemas']['SupplierBody']
export type SupplierCreatePayload =
  components['schemas']['SupplierCreateInputBody']
export type SupplierUpdatePayload =
  components['schemas']['SupplierUpdateInputBody']
export type Purchase = components['schemas']['PurchaseBody']
export type PurchaseQuery = NonNullable<
  operations['list-purchases']['parameters']['query']
>

const CREATE_TIMEOUT_MS = 20_000
// The purchase form stays locked while these reads are pending.
const READ_TIMEOUT_MS = 15_000

export type SupplierQuery = {
  search?: string
  active?: boolean
  limit?: number
  offset?: number
}

export async function listSuppliers({
  search,
  active,
  limit,
  offset,
}: SupplierQuery = {}) {
  const { data, error, response } = await apiClient.GET('/suppliers', {
    params: {
      query: {
        ...(search ? { q: search } : {}),
        ...(active === undefined
          ? {}
          : { is_active: active ? ('true' as const) : ('false' as const) }),
        limit,
        offset,
      },
    },
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar los proveedores.',
    )
  }
  return data
}

export async function getSupplier(id: string): Promise<Supplier> {
  const { data, error, response } = await apiClient.GET('/suppliers/{id}', {
    params: { path: { id } },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar el proveedor.')
  }
  return data
}

export async function createSupplier(
  body: SupplierCreatePayload,
): Promise<Supplier> {
  const { data, error, response } = await apiClient.POST('/suppliers', { body })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos crear el proveedor.')
  }
  return data
}

/** Replaces the whole record, so start from a freshly fetched one. */
export async function updateSupplier(
  id: string,
  body: SupplierUpdatePayload,
): Promise<Supplier> {
  const { data, error, response } = await apiClient.PUT('/suppliers/{id}', {
    params: { path: { id } },
    body,
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos guardar el proveedor.',
    )
  }
  return data
}

export async function listPurchases(query: PurchaseQuery) {
  const { data, error, response } = await apiClient.GET('/purchases', {
    params: { query },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar las compras.')
  }
  return data
}

export const getPurchase = (id: string) =>
  getPurchaseDetail(id, AbortSignal.timeout(READ_TIMEOUT_MS))

/**
 * The received purchase of this supplier that carries the invoice number,
 * ignoring case. The API filter matches substrings, so pages are walked.
 */
export async function findReceivedPurchase(
  supplierId: string,
  invoiceNumber: string,
): Promise<Purchase | null> {
  const wanted = invoiceNumber.trim().toLowerCase()
  const limit = 200
  for (let offset = 0; ; offset += limit) {
    const page = await listPurchases({
      supplier_id: supplierId,
      invoice_number: invoiceNumber.trim(),
      limit,
      offset,
    })
    const match = page.items.find(
      (p) =>
        p.status === 'received' &&
        p.supplier_invoice_number?.toLowerCase() === wanted,
    )
    if (match) return match
    if (offset + limit >= page.total) return null
  }
}

/** Rejects without a status when the outcome is unknown (network or timeout). */
export async function createPurchase(body: CreatePurchaseBody) {
  const { data, error, response } = await apiClient.POST('/purchases', {
    body,
    signal: AbortSignal.timeout(CREATE_TIMEOUT_MS),
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos registrar la compra.',
    )
  }
  return data
}

export async function searchCatalog(
  q: string,
  signal?: AbortSignal,
): Promise<LookupResult[]> {
  const { data, error, response } = await apiClient.GET('/catalog/search', {
    params: { query: { q, limit: 20 } },
    signal,
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos buscar el producto.')
  }
  return data.items ?? []
}

export async function getProduct(id: string): Promise<ProductDetail> {
  const { data, error, response } = await apiClient.GET('/products/{id}', {
    params: { path: { id } },
    signal: AbortSignal.timeout(READ_TIMEOUT_MS),
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar el producto.')
  }
  return data
}

export type FieldProblem = { location: string; value: unknown }

/** The per-field errors of a failed request. */
export function fieldProblems(err: unknown): FieldProblem[] {
  const problems =
    (err as { problemErrors?: components['schemas']['ErrorDetail'][] | null })
      ?.problemErrors ?? []
  return problems.map((p) => ({ location: p.location ?? '', value: p.value }))
}

export function lotConflictValue(
  value: unknown,
): { lotCode: string; expiresOn: string } | null {
  const v = value as { lot_code?: unknown; expires_on?: unknown } | null
  return typeof v?.lot_code === 'string' && typeof v.expires_on === 'string'
    ? { lotCode: v.lot_code, expiresOn: v.expires_on }
    : null
}
