import type { ReactNode } from 'react'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import {
  BadPeriod,
  CARD,
  ReportBlank,
} from '@/components/reports/report-parts'
import { LoadError } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { PAGE_SIZE } from '@/lib/reports'
import { cn } from '@/lib/utils'

/** A page of a report in its card, in whatever state it is. */
export function ReportList<T>({
  query,
  page,
  onPage,
  onResetPeriod,
  badPeriod = false,
  empty,
  children,
}: {
  query: {
    data: { items: T[]; total: number } | undefined
    isError: boolean
    isPlaceholderData: boolean
    refetch: () => unknown
  }
  page: number
  onPage: (page: number) => void
  onResetPeriod?: () => void
  badPeriod?: boolean
  empty: ReactNode
  children: (rows: T[]) => ReactNode
}) {
  const { data } = query
  let body: ReactNode
  if (badPeriod) body = <BadPeriod onReset={() => onResetPeriod?.()} />
  else if (query.isError && !data) {
    body = (
      <LoadError
        title="No pudimos cargar el reporte"
        onRetry={() => void query.refetch()}
      />
    )
  } else if (!data) body = <ListSkeleton />
  else if (data.total === 0) body = empty
  else if (data.items.length === 0) {
    // An old link, or a list that got shorter.
    body = (
      <ReportBlank
        title="Esta página está vacía"
        action={
          <Button variant="outline" size="lg" onClick={() => onPage(1)}>
            Ir a la primera página
          </Button>
        }
      >
        La lista termina antes.
      </ReportBlank>
    )
  } else {
    body = (
      <>
        {children(data.items)}
        <Pager
          page={page}
          total={data.total}
          pageSize={PAGE_SIZE}
          onPageChange={onPage}
        />
      </>
    )
  }
  return (
    <div
      className={cn(
        CARD,
        'overflow-hidden transition-opacity',
        query.isPlaceholderData && 'opacity-60',
      )}
    >
      {body}
    </div>
  )
}
