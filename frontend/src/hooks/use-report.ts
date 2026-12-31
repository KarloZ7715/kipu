import { useOnError } from '@refinedev/core'
import { useEffect } from 'react'
import { useSearchParams } from 'react-router'
import { todayInColombia } from '@/lib/dates'
import { filterDates, readPeriod } from '@/lib/reports'

/** The period of the page, kept in its URL. */
export function usePeriod() {
  const [params, setParams] = useSearchParams()
  const today = todayInColombia()
  const update = (patch: Record<string, string | null>) =>
    setParams(
      (current) => {
        const next = new URLSearchParams(current)
        for (const [key, value] of Object.entries(patch)) {
          if (value) next.set(key, value)
          else next.delete(key)
        }
        return next
      },
      { replace: true },
    )
  const page = Math.max(1, Number.parseInt(params.get('page') ?? '1', 10) || 1)
  return {
    params,
    today,
    period: readPeriod(params, today),
    dates: filterDates(params, today),
    page,
    update,
  }
}

/** Reports a failed query to the app, which ends an expired session. */
export function useReportError(error: unknown) {
  const { mutate: checkError } = useOnError()
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])
}
