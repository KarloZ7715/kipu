import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'
import { useDebouncedValue } from '@/hooks/use-debounced-value'

/** List filters kept in the query string, with a debounced text search. */
export function useUrlFilters(searchKey: string) {
  const [params, setParams] = useSearchParams()

  const update = (
    patch: Record<string, string | null>,
    { replace = true }: { replace?: boolean } = {},
  ) => {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        for (const [key, value] of Object.entries(patch)) {
          if (value) next.set(key, value)
          else next.delete(key)
        }
        return next
      },
      { replace },
    )
  }

  const page = Math.max(1, Number.parseInt(params.get('page') ?? '1', 10) || 1)
  const search = params.get(searchKey) ?? ''
  const [input, setInput] = useState(search)
  const debounced = useDebouncedValue(input, 250)

  // Follow Back, Forward, and cleared filters.
  const [seen, setSeen] = useState(search)
  if (seen !== search) {
    setSeen(search)
    if (search !== input.trim()) setInput(search)
  }

  useEffect(() => {
    if (debounced.trim() !== search) {
      update({ [searchKey]: debounced.trim() || null, page: null })
    }
    // Only typing drives the URL; reacting to the URL would undo navigation.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [debounced])

  return { params, page, update, search, input, setInput }
}
