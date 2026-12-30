import { useOnError } from '@refinedev/core'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  buildCatalogIndex,
  type CatalogItem,
  type CatalogSnapshot,
  loadSnapshot,
  syncCatalog,
} from '@/lib/pos-catalog-db'
import { getPosCatalog } from '@/providers/pos-provider'

const REFRESH_MS = 5 * 60 * 1000

/**
 * The sellable catalog: the device's copy at once, kept current on mount, every
 * few minutes, and on reconnecting.
 */
export function usePosCatalog(tenantId: string) {
  const { mutate: checkError } = useOnError()
  const [snapshot, setSnapshot] = useState<CatalogSnapshot | null>(null)
  /** Found online and not yet in the snapshot. */
  const [extras, setExtras] = useState<CatalogItem[]>([])
  const [failed, setFailed] = useState(false)
  const current = useRef<CatalogSnapshot | null>(null)
  const queue = useRef<Promise<CatalogSnapshot | null>>(Promise.resolve(null))

  const adopt = useCallback((next: CatalogSnapshot) => {
    if (current.current === next) return
    current.current = next
    setSnapshot(next)
    setExtras([])
  }, [])

  const run = useCallback(async () => {
    try {
      current.current ??= await loadSnapshot(tenantId)
      if (current.current) setSnapshot(current.current)
      adopt(await syncCatalog(tenantId, current.current, getPosCatalog))
      setFailed(false)
    } catch (err) {
      // Offline is normal here; only an expired session needs acting on.
      if ((err as { statusCode?: number }).statusCode === 401) checkError(err)
      setFailed(true)
    }
    return current.current
  }, [tenantId, adopt, checkError])

  const runRef = useRef(run)
  useEffect(() => {
    runRef.current = run
  }, [run])

  /**
   * Resolves to the newest snapshot there is. Always asks again after any
   * request in flight, which may be older than the change that prompted this.
   */
  const refresh = useCallback(() => {
    queue.current = queue.current.then(() => runRef.current())
    return queue.current
  }, [])

  useEffect(() => {
    void refresh()
    const again = () => void refresh()
    const timer = setInterval(again, REFRESH_MS)
    window.addEventListener('online', again)
    return () => {
      clearInterval(timer)
      window.removeEventListener('online', again)
    }
  }, [refresh])

  const index = useMemo(() => {
    const items = snapshot?.items ?? []
    return buildCatalogIndex(
      extras.length
        ? [
            ...items.filter(
              (i) =>
                !extras.some((e) => e.presentation_id === i.presentation_id),
            ),
            ...extras,
          ]
        : items,
    )
  }, [snapshot, extras])

  const remember = useCallback((item: CatalogItem) => {
    setExtras((prev) => [
      ...prev.filter((i) => i.presentation_id !== item.presentation_id),
      item,
    ])
  }, [])

  return { snapshot, index, failed, refresh, remember }
}
