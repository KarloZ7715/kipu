import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { PaymentBreakdown } from '@/components/reports/payment-breakdown'
import {
  BadPeriod,
  CARD,
  ReportActions,
  ReportBlank,
  ReportGate,
  ReportPage,
  TD,
  TH,
} from '@/components/reports/report-parts'
import { ReportsIllustration } from '@/components/reports/reports-illustration'
import { SalesChart } from '@/components/reports/sales-chart'
import { LoadError } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { usePeriod, useReportError } from '@/hooks/use-report'
import {
  monthSoFar,
  monthStart,
  periodTitle,
  returnsCount,
  type SalesBucket,
  salesBuckets,
  salesCount,
  type SalesFigures,
  showsMonths,
  todayTitle,
  wholeCop,
} from '@/lib/reports'
import { cn } from '@/lib/utils'
import { getStockAlerts } from '@/providers/inventory-provider'
import { getSalesReport, reportFileUrl } from '@/providers/reports-provider'

export function ReportsSummaryPage() {
  return (
    <ReportGate title="Resumen">
      <Summary />
    </ReportGate>
  )
}

const salesQuery = (from: string, to: string) => ({
  queryKey: ['reports', 'sales', from, to],
  queryFn: () => getSalesReport({ from, to }),
  // Coming back after a sale must show it.
  staleTime: 0,
  retry: false,
})

function Summary() {
  const { today, period, dates, update } = usePeriod()
  const month = useQuery(salesQuery(monthStart(today), today))
  const sales = useQuery({
    ...salesQuery(period?.from ?? '', period?.to ?? ''),
    enabled: period !== null,
    placeholderData: keepPreviousData,
  })
  useReportError(month.error ?? sales.error)
  const data = sales.data
  const empty =
    data && data.totals.sale_count === 0 && data.totals.return_count === 0

  return (
    <ReportPage title="Resumen">
      <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
        {month.isError && !month.data ? (
          <div className={cn(CARD, 'md:col-span-2')}>
            <LoadError
              compact
              title="No pudimos cargar tus ventas"
              onRetry={() => void month.refetch()}
            />
          </div>
        ) : (
          <>
            <Figures
              title={todayTitle(today)}
              figures={month.data?.days.at(-1)}
            />
            <Figures title={monthSoFar(today)} figures={month.data?.totals} />
          </>
        )}
        <StockToReview />
      </div>

      <div className="mt-2 flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-base font-bold">
          {period ? periodTitle(period) : 'Ventas del periodo'}
        </h2>
        <ReportActions
          dates={dates}
          onPeriod={(from, to) => update({ date_from: from, date_to: to })}
          fileUrl={period && data && !empty ? reportFileUrl('sales', period) : null}
        />
      </div>

      {!period ? (
        <div className={CARD}>
          <BadPeriod
            onReset={() => update({ date_from: null, date_to: null })}
          />
        </div>
      ) : sales.isError && !data ? (
        <div className={CARD}>
          <LoadError
            title="No pudimos cargar el reporte"
            onRetry={() => void sales.refetch()}
          />
        </div>
      ) : !data ? (
        <Skeleton className="h-72 w-full rounded-xl" aria-busy="true" />
      ) : empty ? (
        <div className={CARD}>
          <ReportBlank
            illustration={<ReportsIllustration />}
            title="Aún no hay ventas en estas fechas"
            action={
              <Button
                size="lg"
                nativeButton={false}
                render={<Link to="/vender" />}
              >
                Ir a Vender
              </Button>
            }
          >
            Elige otro periodo, o haz tu primera venta para ver aquí cómo va el
            negocio.
          </ReportBlank>
        </div>
      ) : (
        <div
          className={cn(
            'flex flex-col gap-4 transition-opacity',
            sales.isPlaceholderData && 'opacity-60',
          )}
        >
          <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
            <section className={cn(CARD, 'min-w-0 p-5 max-sm:p-4')}>
              <h3 className="mb-3 text-sm font-semibold">
                {showsMonths(data.days) ? 'Ventas por mes' : 'Ventas por día'}
              </h3>
              <SalesChart buckets={salesBuckets(data.days)} />
            </section>
            <section className={cn(CARD, 'p-5 max-sm:p-4')}>
              <h3 className="mb-3 text-sm font-semibold">Cómo te pagaron</h3>
              <PaymentBreakdown payments={data.payments} />
            </section>
          </div>
          <Details
            buckets={salesBuckets(data.days).reverse()}
            totals={data.totals}
            months={showsMonths(data.days)}
          />
        </div>
      )}
    </ReportPage>
  )
}

function Figures({
  title,
  figures,
}: {
  title: string
  figures: SalesFigures | undefined
}) {
  return (
    <section className={cn(CARD, 'flex flex-col p-5 max-sm:p-4')}>
      <h2 className="text-[13px] font-semibold text-muted-foreground">
        {title}
      </h2>
      {figures ? (
        <>
          <p className="mt-2 text-[30px] leading-9 font-extrabold break-all">
            {wholeCop(figures.total_cents)}
          </p>
          <p className="text-xs text-muted-foreground">
            Vendido, menos devoluciones
          </p>
          <dl className="mt-3 grid grid-cols-2 gap-4 border-t border-border pt-3">
            <div>
              <dt className="text-xs text-muted-foreground">Ventas</dt>
              <dd className="text-[15px] font-bold tabular-nums">
                {figures.sale_count.toLocaleString('es-CO')}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Utilidad bruta</dt>
              <dd
                className={cn(
                  'text-[15px] font-bold break-all tabular-nums',
                  figures.profit_cents < 0 && 'text-destructive',
                )}
              >
                {wholeCop(figures.profit_cents)}
              </dd>
            </div>
          </dl>
        </>
      ) : (
        <Skeleton className="mt-3 h-24 w-full" aria-busy="true" />
      )}
    </section>
  )
}

function StockToReview() {
  // The app shell reads the same counts for its badge.
  const { data, isError } = useQuery({
    queryKey: ['stock-alerts'],
    queryFn: getStockAlerts,
    retry: false,
  })
  const bad = 'bg-destructive-tint text-destructive'
  const rows = data
    ? [
        {
          tab: 'negativo',
          count: data.negative_count,
          text: ['producto en negativo', 'productos en negativo'],
          tone: bad,
        },
        {
          tab: 'vencer',
          count: data.expired_count,
          text: ['lote vencido con existencias', 'lotes vencidos con existencias'],
          tone: bad,
        },
        {
          tab: 'bajo',
          count: data.low_count,
          text: ['producto por agotarse', 'productos por agotarse'],
          tone: 'bg-paper-note text-maiz-ink',
        },
      ].filter((row) => row.count > 0)
    : []
  return (
    <section
      className={cn(
        CARD,
        'flex flex-col p-5 max-sm:p-4 md:max-lg:col-span-2',
      )}
    >
      <h2 className="text-[13px] font-semibold text-muted-foreground">
        Por revisar en inventario
      </h2>
      {isError && !data ? (
        <p className="mt-3 text-sm">No pudimos revisar tus alertas.</p>
      ) : !data ? (
        <Skeleton className="mt-3 h-24 w-full" aria-busy="true" />
      ) : rows.length === 0 ? (
        <p className="mt-3 text-sm font-medium">Todo en orden.</p>
      ) : (
        <ul className="mt-2 flex flex-col">
          {rows.map((row) => (
            <li key={row.tab}>
              <Link
                to={`/inventario/alertas?tab=${row.tab}`}
                className="flex min-h-9 items-center gap-2.5 text-sm font-medium hover:underline max-md:min-h-11"
              >
                <span
                  className={cn(
                    'inline-flex min-w-8 justify-center rounded-full px-2 py-0.5 text-xs font-bold tabular-nums',
                    row.tone,
                  )}
                >
                  {row.count}
                </span>
                {row.text[row.count === 1 ? 0 : 1]}
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

const COLUMNS: { label: string; value: (f: SalesFigures) => string }[] = [
  { label: 'Ventas', value: (f) => f.sale_count.toLocaleString('es-CO') },
  {
    label: 'Devoluciones',
    value: (f) => f.return_count.toLocaleString('es-CO'),
  },
  { label: 'Total', value: (f) => wholeCop(f.total_cents) },
  { label: 'Impuestos', value: (f) => wholeCop(f.total_cents - f.net_cents) },
  { label: 'Costo', value: (f) => wholeCop(f.cost_cents) },
  { label: 'Utilidad bruta', value: (f) => wholeCop(f.profit_cents) },
]

function Details({
  buckets,
  totals,
  months,
}: {
  buckets: SalesBucket[]
  totals: SalesFigures
  months: boolean
}) {
  const cells = (figures: SalesFigures) =>
    COLUMNS.map(({ label, value }, i) => {
      const profit = i === COLUMNS.length - 1
      return (
        <td
          key={label}
          className={cn(
            TD,
            'text-right whitespace-nowrap tabular-nums',
            profit && 'font-semibold',
            profit && figures.profit_cents < 0 && 'text-destructive',
          )}
        >
          {value(figures)}
        </td>
      )
    })
  return (
    <div className={cn(CARD, 'overflow-hidden')}>
      <table className="hidden w-full border-separate border-spacing-0 text-sm lg:table">
        <caption className="sr-only">
          {months ? 'Ventas de cada mes' : 'Ventas de cada día'}
        </caption>
        <thead>
          <tr className="bg-background/60 text-xs font-semibold text-muted-foreground">
            <th scope="col" className={cn(TH, 'text-left')}>
              {months ? 'Mes' : 'Fecha'}
            </th>
            {COLUMNS.map(({ label }) => (
              <th key={label} scope="col" className={cn(TH, 'text-right')}>
                {label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {buckets.map((bucket) => (
            <tr key={bucket.key}>
              <th
                scope="row"
                className={cn(TD, 'text-left font-semibold whitespace-nowrap')}
              >
                {bucket.label}
              </th>
              {cells(bucket)}
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr className="bg-background/60 font-bold">
            <th scope="row" className={cn(TD, 'text-left')}>
              Total
            </th>
            {cells(totals)}
          </tr>
        </tfoot>
      </table>
      <ul className="divide-y divide-border lg:hidden">
        {buckets.map((bucket) => (
          <li key={bucket.key} className="flex flex-col gap-1 px-4 py-3">
            <p className="flex flex-wrap justify-between gap-x-3 text-sm font-semibold tabular-nums">
              <span>{bucket.label}</span>
              <span>
                <span className="sr-only">Total </span>
                {wholeCop(bucket.total_cents)}
              </span>
            </p>
            <p className="flex flex-wrap justify-between gap-x-3 text-xs text-muted-foreground tabular-nums">
              <span>
                {salesCount(bucket.sale_count)}
                {bucket.return_count > 0 &&
                  ` · ${returnsCount(bucket.return_count)}`}
              </span>
              <span
                className={cn(bucket.profit_cents < 0 && 'text-destructive')}
              >
                Utilidad {wholeCop(bucket.profit_cents)}
              </span>
            </p>
          </li>
        ))}
      </ul>
      <section className="border-t border-border bg-background/60 px-4 py-3 lg:hidden">
        <h3 className="text-sm font-bold">Total del periodo</h3>
        <dl className="mt-2 flex flex-col gap-1 text-sm">
          {COLUMNS.filter(
            ({ label }) =>
              label !== 'Devoluciones' || totals.return_count > 0,
          ).map(({ label, value }) => (
            <div key={label} className="flex justify-between gap-3">
              <dt className="text-muted-foreground">{label}</dt>
              <dd
                className={cn(
                  'font-semibold tabular-nums',
                  label === 'Utilidad bruta' &&
                    totals.profit_cents < 0 &&
                    'text-destructive',
                )}
              >
                {value(totals)}
              </dd>
            </div>
          ))}
        </dl>
      </section>
    </div>
  )
}
