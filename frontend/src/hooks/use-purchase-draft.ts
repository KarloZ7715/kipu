import { useCallback, useRef, useState } from 'react'
import { todayInColombia } from '@/lib/dates'
import {
  emptyDraft,
  hasUnsavedData,
  loadDraft,
  type PurchaseDraft,
  removeDraft,
  saveDraft,
} from '@/lib/purchase-draft'

/** The draft of this user, written to sessionStorage on every change. */
export function usePurchaseDraft(storageKey: string) {
  const [draft, setDraft] = useState(
    () => loadDraft(storageKey) ?? emptyDraft(todayInColombia()),
  )
  const latest = useRef(draft)
  const finished = useRef(false)

  const update = useCallback(
    (change: (current: PurchaseDraft) => PurchaseDraft) => {
      if (finished.current) return
      const next = change(latest.current)
      latest.current = next
      setDraft(next)
      if (hasUnsavedData(next)) saveDraft(storageKey, next)
      else removeDraft(storageKey)
    },
    [storageKey],
  )

  /** The draft as of now, for work that outlives a render. */
  const getDraft = useCallback(() => latest.current, [])

  /** Forgets the draft once its purchase is posted. */
  const finish = useCallback(() => {
    finished.current = true
    removeDraft(storageKey)
  }, [storageKey])

  return { draft, getDraft, update, finish }
}
