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

export type StockAlerts = components['schemas']['StockAlertsOutputBody']
export type NegativeStockList = components['schemas']['NegativeStockOutputBody']
export type LowStockList = components['schemas']['LowStockOutputBody']
export type StockCountList = components['schemas']['StockCountsOutputBody']
export type ListedStockCount = components['schemas']['ListedStockCountBody']
export type AdjustStockPayload = components['schemas']['AdjustStockInputBody']
export type DisposeBatchPayload = components['schemas']['DisposeBatchInputBody']
export type CountStockPayload = components['schemas']['CountStockInputBody']
export type StockCount = components['schemas']['StockCountBody']

// A write without an answer in this time is treated as unconfirmed.
const WRITE_TIMEOUT_MS = 20_000
const ALERTS_FAILED = 'No pudimos cargar las alertas.'

export async function getStockAlerts(): Promise<StockAlerts> {
  const { data, error, response } = await apiClient.GET(
    '/inventory/stock-alerts',
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, ALERTS_FAILED)
  }
  return data
}

export async function getNegativeStock(query: {
  limit: number
  offset: number
}): Promise<NegativeStockList> {
  const { data, error, response } = await apiClient.GET(
    '/inventory/negative-stock',
    { params: { query } },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, ALERTS_FAILED)
  }
  return data
}

export async function getLowStock(query: {
  limit: number
  offset: number
}): Promise<LowStockList> {
  const { data, error, response } = await apiClient.GET(
    '/inventory/low-stock',
    { params: { query } },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, ALERTS_FAILED)
  }
  return data
}

export async function getStockCounts(query: {
  only_differences: boolean
  limit: number
}): Promise<StockCountList> {
  const { data, error, response } = await apiClient.GET('/inventory/counts', {
    params: { query },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar los conteos.')
  }
  return data
}

export async function countStock(body: CountStockPayload): Promise<StockCount> {
  const { data, error, response } = await apiClient.POST('/inventory/counts', {
    body,
    signal: AbortSignal.timeout(WRITE_TIMEOUT_MS),
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos guardar el conteo.')
  }
  return data
}

export async function adjustStock(body: AdjustStockPayload): Promise<void> {
  const { error, response } = await apiClient.POST('/inventory/adjustments', {
    body,
    signal: AbortSignal.timeout(WRITE_TIMEOUT_MS),
  })
  if (!response.ok) {
    throw toHttpError(response.status, error, 'No pudimos guardar el ajuste.')
  }
}

export async function disposeBatch(body: DisposeBatchPayload): Promise<void> {
  const { error, response } = await apiClient.POST(
    '/inventory/batch-disposals',
    { body, signal: AbortSignal.timeout(WRITE_TIMEOUT_MS) },
  )
  if (!response.ok) {
    throw toHttpError(response.status, error, 'No pudimos registrar la baja.')
  }
}

export type ExpiringBatches =
  components['schemas']['ExpiringBatchesOutputBody']
export type ExpiringBatch = components['schemas']['ExpiringBatchBody']
export type ExpiringBatchesQuery = NonNullable<
  operations['list-expiring-batches']['parameters']['query']
>
export type LotTrackingPayload =
  operations['configure-lot-tracking']['requestBody']['content']['application/json']

export async function getExpiringBatches(
  query: ExpiringBatchesQuery,
): Promise<ExpiringBatches> {
  const { data, error, response } = await apiClient.GET(
    '/inventory/expiring-batches',
    { params: { query } },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, ALERTS_FAILED)
  }
  return data
}

export async function setLotTracking(
  productId: string,
  body: LotTrackingPayload,
): Promise<void> {
  const { error, response } = await apiClient.PUT(
    '/products/{id}/lot-tracking',
    {
      params: { path: { id: productId } },
      body,
      signal: AbortSignal.timeout(WRITE_TIMEOUT_MS),
    },
  )
  if (!response.ok) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cambiar el control por lotes.',
    )
  }
}
