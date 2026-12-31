import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { TD, TH } from '@/components/reports/report-parts'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

export type Column<T> = {
  label: string
  value: (row: T) => ReactNode
  /** Reads as bad news. */
  bad?: (row: T) => boolean
  strong?: boolean
}

type ProductRow = {
  product_id: string
  product_name: string
  is_active: boolean
}

/** Products by row, with a list of cards on narrow screens. */
export function ReportTable<T extends ProductRow>({
  caption,
  rows,
  columns,
  badge,
  main,
  details,
}: {
  caption: string
  rows: T[]
  columns: Column<T>[]
  badge?: (row: T) => ReactNode
  /**
   * The column that stands beside the name on narrow screens. A short label
   * shows under the figure; without one only screen readers get the label.
   */
  main: Column<T> & { shortLabel?: string }
  details: (row: T) => ReactNode
}) {
  const name = (row: T) => (
    <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <Link
        to={`/catalogo/productos/${row.product_id}/kardex`}
        className="font-semibold break-words hover:text-monte hover:underline"
      >
        {row.product_name}
      </Link>
      {!row.is_active && <Badge variant="secondary">Inactivo</Badge>}
      {badge?.(row)}
    </span>
  )
  const tone = (column: Column<T>, row: T) =>
    column.bad?.(row) && 'text-destructive'
  return (
    <>
      <table className="hidden w-full border-separate border-spacing-0 text-sm lg:table">
        <caption className="sr-only">{caption}</caption>
        <thead>
          <tr className="bg-background/60 text-xs font-semibold text-muted-foreground">
            <th scope="col" className={cn(TH, 'text-left')}>
              Producto
            </th>
            {columns.map((column) => (
              <th
                key={column.label}
                scope="col"
                className={cn(TH, 'text-right')}
              >
                {column.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.product_id}>
              <th scope="row" className={cn(TD, 'text-left font-normal')}>
                {name(row)}
              </th>
              {columns.map((column) => (
                <td
                  key={column.label}
                  className={cn(
                    TD,
                    'text-right whitespace-nowrap tabular-nums',
                    column.strong && 'font-semibold',
                    tone(column, row),
                  )}
                >
                  {column.value(row)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      <ul className="divide-y divide-border lg:hidden">
        {rows.map((row) => (
          <li key={row.product_id} className="flex flex-col gap-1 px-4 py-3">
            <div className="flex items-start justify-between gap-3 text-sm">
              {name(row)}
              <p className="shrink-0 text-right">
                {!main.shortLabel && (
                  <span className="sr-only">{main.label}: </span>
                )}
                <span
                  className={cn(
                    'block font-semibold tabular-nums',
                    tone(main, row),
                  )}
                >
                  {main.value(row)}
                </span>
                {main.shortLabel && (
                  <span className="block text-[11px] text-muted-foreground">
                    {main.shortLabel}
                  </span>
                )}
              </p>
            </div>
            <p className="flex flex-wrap justify-between gap-x-3 text-xs text-muted-foreground tabular-nums">
              {details(row)}
            </p>
          </li>
        ))}
      </ul>
    </>
  )
}
