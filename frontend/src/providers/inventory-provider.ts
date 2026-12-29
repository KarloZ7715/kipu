import { apiClient } from '@/api/client'
import type { components, operations } from '@/api/schema'
import { toHttpError } from '@/providers/data-provider'

export type KardexResponse = components['schemas']['KardexListOutputBody']
export type KardexMovement = components['schemas']['KardexMovementBody']
export type KardexBalance = components['schemas']['KardexBalanceBody']
export type KardexSummary = components['schemas']['KardexSummaryBody']
export type KardexMovementType = KardexMovement['type']
export type PurchaseDetail = components['schemas']['PurchaseDetailBody']

export type ProductBatches = components['schemas']['ProductBatchesOutputBody']
export type ProductBatch = components['schemas']['ProductBatchBody']
export type CostAdjustmentPayload =
  components['schemas']['AdjustCostInputBody']
export type CostAdjustment = components['schemas']['CostAdjustmentBody']
export type ReversalPreview =
  components['schemas']['PurchaseReversalPreviewOutputBody']
export type ReversalBalance =
  components['schemas']['PurchaseReversalBalanceBody']
export type ReversalBlocker =
  components['schemas']['PurchaseReversalBlockerBody']

export type KardexQuery = NonNullable<
  operations['list-product-movements']['parameters']['query']
>

export async function getProductMovements(
  productId: string,
  query: KardexQuery,
): Promise<KardexResponse> {
  const { data, error, response } = await apiClient.GET(
    '/products/{id}/movements',
    {
      params: {
        path: { id: productId },
        query,
      },
    },
  )
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar el kárdex de este producto.',
    )
  }
  return data
}

export async function getPurchaseDetail(
  purchaseId: string,
  signal?: AbortSignal,
): Promise<PurchaseDetail> {
  const { data, error, response } = await apiClient.GET('/purchases/{id}', {
    params: {
      path: { id: purchaseId },
    },
    signal,
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar el detalle de la compra.',
    )
  }
  return data
}

export async function getProductBatches(
  productId: string,
): Promise<ProductBatches> {
  const { data, error, response } = await apiClient.GET(
    '/products/{id}/batches',
    { params: { path: { id: productId } } },
  )
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar el stock de este producto.',
    )
  }
  return data
}

export async function adjustProductCost(
  body: CostAdjustmentPayload,
): Promise<CostAdjustment> {
  const { data, error, response } = await apiClient.POST(
    '/inventory/cost-adjustments',
    { body },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos corregir el costo.')
  }
  return data
}

export async function getPurchaseReversalPreview(
  purchaseId: string,
): Promise<ReversalPreview> {
  const { data, error, response } = await apiClient.GET(
    '/purchases/{id}/reversal-preview',
    { params: { path: { id: purchaseId } } },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos revisar la compra.')
  }
  return data
}

export async function reversePurchase(
  purchaseId: string,
  reason: string,
): Promise<PurchaseDetail> {
  const { data, error, response } = await apiClient.POST(
    '/purchases/{id}/reversal',
    { params: { path: { id: purchaseId } }, body: { reason } },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos reversar la compra.')
  }
  return data
}
