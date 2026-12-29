import { useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'
import { EmptyCountsIllustration } from '@/components/brand/inventory-illustrations'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { LoadError } from '@/components/state-blocks'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { dateInColombia, todayInColombia } from '@/lib/dates'
import { formatTimeInColombia, parseQtyToMilli } from '@/lib/kardex'
import { type BaseUnit, getBaseUnitShortLabel } from '@/lib/money'
import { compareCount, comparisonLabel, formatMilli } from '@/lib/stock'
import { getStockCounts } from '@/providers/inventory-provider'

// The API has no date filter; counts come newest first.
const LIMIT = 200

export function TodaysCounts() {
  const { mutate: checkError } = useOnError()
  const [onlyDifferences, setOnlyDifferences] = useState(false)
  const { data, error, refetch } = useQuery({
    queryKey: ['stock-counts', onlyDifferences],
    queryFn: () =>
      getStockCounts({ only_differences: onlyDifferences, limit: LIMIT }),
    retry: false,
  })
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const today = todayInColombia()
  const counts = data?.items.filter(
    (c) => dateInColombia(c.created_at) === today,
  )
  const full = counts?.length === LIMIT

  return (
    <section
      aria-labelledby="todays-counts"
      className="rounded-xl border border-border bg-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
        <h2 id="todays-counts" className="text-sm font-bold">
          Conteos de hoy
          {counts && (
            <span className="ml-2 font-normal text-muted-foreground tabular-nums">
              {counts.length}
              {full && '+'}
            </span>
          )}
        </h2>
        <ToggleGroup
          aria-label="Filtrar conteos"
          value={[onlyDifferences ? 'diff' : 'all']}
          onValueChange={(values) => {
            if (values[0]) setOnlyDifferences(values[0] === 'diff')
          }}
          spacing={1}
        >
          <ToggleGroupItem value="all" variant="outline" className="h-10">
            Todos
          </ToggleGroupItem>
          <ToggleGroupItem value="diff" variant="outline" className="h-10">
            Solo diferencias
          </ToggleGroupItem>
        </ToggleGroup>
      </div>

      {!counts ? (
        error ? (
          <LoadError
            title="No pudimos cargar los conteos"
            onRetry={() => void refetch()}
          />
        ) : (
          <ListSkeleton />
        )
      ) : counts.length === 0 ? (
        onlyDifferences ? (
          <p className="px-4 py-8 text-center text-sm text-muted-foreground">
            Hoy no hay conteos con diferencias.
          </p>
        ) : (
          <div className="kx-blank">
            <EmptyCountsIllustration />
            <h3 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
              Empieza a contar
            </h3>
            <p className="mt-1 max-w-[46ch] text-sm text-pretty text-muted-foreground">
              Escanea o busca un producto. Cada conteo queda anudado aquí.
            </p>
          </div>
        )
      ) : (
        <ul className="relative py-1">
          {/* The pita the knots are tied on. */}
          <span
            aria-hidden="true"
            className="absolute top-3 bottom-3 left-[25px] w-0.5 rounded bg-monte"
          />
          {counts.map((count) => {
            const comparison = compareCount(
              parseQtyToMilli(count.system_quantity),
              parseQtyToMilli(count.counted_quantity),
            )
            const match = comparison.status === 'match'
            return (
              <li key={count.id} className="relative flex gap-3 py-2.5 pr-4 pl-3.5">
                <svg
                  aria-hidden="true"
                  width="24"
                  height="28"
                  viewBox="-8 -8 16 20"
                  fill="none"
                  className="relative shrink-0"
                >
                  <Knot fill={match ? '#1F5C43' : '#F2B632'} />
                </svg>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                    <p className="font-semibold break-words">
                      {count.product_name}
                      {count.lot_code && (
                        <span className="ml-1.5 font-mono text-xs font-normal">
                          {count.lot_code}
                        </span>
                      )}
                    </p>
                    <p
                      className={
                        match
                          ? 'font-bold text-monte tabular-nums'
                          : 'font-bold text-maiz-ink tabular-nums'
                      }
                    >
                      {comparisonLabel(comparison)}
                    </p>
                  </div>
                  <p className="text-xs text-muted-foreground tabular-nums">
                    {formatTimeInColombia(count.created_at)} ·{' '}
                    {count.created_by_name} · Contado{' '}
                    {formatMilli(parseQtyToMilli(count.counted_quantity))}{' '}
                    {getBaseUnitShortLabel(count.base_unit as BaseUnit)}
                  </p>
                  {count.note && (
                    <p className="font-hand text-[20px] leading-6 font-bold break-words text-anil">
                      {count.note}
                    </p>
                  )}
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
