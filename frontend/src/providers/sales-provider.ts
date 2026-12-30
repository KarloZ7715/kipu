import { apiClient } from '@/api/client'
import type { components, operations } from '@/api/schema'
import type { Approval } from '@/lib/approval'
import type { Sale } from '@/lib/receipt'
import type { ReturnItem, SaleReturns } from '@/lib/returns'
import {
  type CatalogHttpError,
  getCatalogErrorStatus,
  toHttpError,
} from '@/providers/data-provider'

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

export async function getSaleReturns(id: string): Promise<SaleReturns> {
  const { data, error, response } = await apiClient.GET('/sales/{id}/returns', {
    params: { path: { id } },
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar las devoluciones.',
    )
  }
  return data
}

export async function previewReturn(
  id: string,
  items: ReturnItem[],
): Promise<components['schemas']['ReturnPreviewOutputBody']> {
  const { data, error, response } = await apiClient.POST(
    '/sales/{id}/returns/preview',
    { params: { path: { id } }, body: { items } },
  )
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos calcular la devolución.',
    )
  }
  return data
}

/** A retry must send the same body, with its ID, so nothing goes back twice. */
export async function createReturn(
  id: string,
  body: Omit<
    components['schemas']['CreateReturnInputBody'],
    '$schema' | 'approval'
  >,
  approval: Approval | null,
): Promise<void> {
  const { data, error, response } = await apiClient.POST(
    '/sales/{id}/returns',
    {
      params: { path: { id } },
      body: {
        ...body,
        ...(approval && {
          approval: { user_id: approval.userId, pin: approval.pin },
        }),
      },
    },
  )
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos registrar la devolución.',
    )
  }
}

/** What a rejected return says to the person at the register. */
export function returnErrorMessage(err: unknown): string {
  switch (getCatalogErrorStatus(err)) {
    case 401:
      return 'Tu sesión expiró. Inicia sesión de nuevo.'
    case 403:
      return 'No tienes permiso para esta devolución.'
    case 404:
      return 'Ya no encontramos la venta o el turno. Recarga la página.'
    case 409:
      switch ((err as CatalogHttpError).detail) {
        case 'cash session is closed':
          return 'Ese turno ya se cerró. Abre otro para devolver.'
        case 'more than what is left to return':
        case 'refunds do not match what is due':
          return 'Esta venta acaba de tener otra devolución. Revisa las cantidades y el valor.'
        case 'lot is expired':
          return 'Un lote acaba de vencer. Ese producto ya no vuelve a la venta.'
        case 'lot tracking of the product changed after the sale':
          return 'Un producto empezó o dejó de manejar lotes después de esta venta, y no se puede devolver aquí.'
        default:
          return 'La venta cambió mientras trabajabas. Recarga la página.'
      }
    case 422:
      return 'Revisa los datos: hay un valor inválido.'
    default:
      return 'No pudimos completar la devolución. Intenta de nuevo.'
  }
}
