import { useInvalidate } from '@refinedev/core'
import { useQueryClient } from '@tanstack/react-query'

/** Refetches everything a cost correction or a purchase reversal changes. */
export function useRefreshStock() {
  const queryClient = useQueryClient()
  const invalidate = useInvalidate()

  return () => {
    for (const key of [
      'product-kardex',
      'product-batches',
      'purchase-detail',
      'purchase-reversal-preview',
    ]) {
      void queryClient.invalidateQueries({ queryKey: [key] })
    }
    void invalidate({ resource: 'products', invalidates: ['all'] })
  }
}
