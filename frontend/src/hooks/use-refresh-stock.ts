import { useInvalidate } from '@refinedev/core'
import { useQueryClient } from '@tanstack/react-query'

/** Refetches everything a stock movement or a catalog change affects. */
export function useRefreshStock() {
  const queryClient = useQueryClient()
  const invalidate = useInvalidate()

  return () => {
    for (const key of [
      'product-kardex',
      'product-batches',
      'purchase-detail',
      'purchases',
      'stock-alerts',
      'negative-stock',
      'low-stock',
      'stock-counts',
      'expiring-batches',
      'purchase-product',
    ]) {
      void queryClient.invalidateQueries({ queryKey: [key] })
    }
    // Avoid refetching an active preview right before it unmounts (which would 409).
    void queryClient.invalidateQueries({
      queryKey: ['purchase-reversal-preview'],
      refetchType: 'none',
    })
    void invalidate({ resource: 'products', invalidates: ['all'] })
  }
}
