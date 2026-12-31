import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ReportList } from '@/components/reports/report-list'
import {
  ReportActions,
  ReportBlank,
  ReportGate,
  ReportPage,
} from '@/components/reports/report-parts'
import { type Column, ReportTable } from '@/components/reports/report-table'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { usePeriod, useReportError } from '@/hooks/use-report'
import { margin, paging, stockLabel, wholeCop } from '@/lib/reports'
import { cn } from '@/lib/utils'
import {
  getProductSales,
  type ProductSales,
  type ProductSort,
  reportFileUrl,
} from '@/providers/reports-provider'

const SORTS: { value: ProductSort; param: string; label: string }[] = [
  { value: 'quantity', param: 'cantidad', label: 'Más vendidos' },
  { value: 'net', param: 'ingresos', label: 'Más ingresos' },
  { value: 'profit', param: 'utilidad', label: 'Más utilidad' },
]

const loses = (row: ProductSales) => row.profit_cents < 0
const marginOf = (row: ProductSales) =>
  margin(row.profit_cents, row.net_cents) ?? '—'
const SOLD: Column<ProductSales> = {
  label: 'Vendido',
  value: (row) => stockLabel(row.quantity, row.base_unit),
}
const NET: Column<ProductSales> = {
  label: 'Sin impuestos',
  value: (row) => wholeCop(row.net_cents),
}
const COST: Column<ProductSales> = {
  label: 'Costo',
  value: (row) => wholeCop(row.cost_cents),
}
const PROFIT: Column<ProductSales> = {
  label: 'Utilidad bruta',
  value: (row) => wholeCop(row.profit_cents),
  bad: loses,
  strong: true,
}
const MARGIN: Column<ProductSales> = {
  label: 'Margen',
  value: marginOf,
  bad: loses,
}
const ON_HAND: Column<ProductSales> = {
  label: 'Quedan',
  value: (row) => stockLabel(row.on_hand, row.base_unit),
}
const COLUMNS = [SOLD, NET, COST, PROFIT, MARGIN, ON_HAND]

type Metric = Column<ProductSales> & {
  shortLabel: string
  /** The order this figure answers to, when the list can be sorted by it. */
  sort?: ProductSort
}
// On narrow screens the figure of the order stands beside the name.
const METRICS: Metric[] = [
  { ...SOLD, shortLabel: 'Vendidos', sort: 'quantity' },
  { ...NET, shortLabel: 'Ingresos', sort: 'net' },
  { ...PROFIT, shortLabel: 'Utilidad', sort: 'profit' },
  { ...COST, shortLabel: 'Costo' },
  { ...MARGIN, shortLabel: 'Margen' },
  { ...ON_HAND, shortLabel: 'Quedan' },
]

export function ProductsReportPage() {
  return (
    <ReportGate title="Productos">
      <Products />
    </ReportGate>
  )
}

function Products() {
  const { params, period, dates, page, update } = usePeriod()
  const sort = SORTS.find((s) => s.param === params.get('orden')) ?? SORTS[0]
  const query = useQuery({
    queryKey: ['reports', 'products', period, sort.value, page],
    queryFn: () => getProductSales(period!, sort.value, paging(page)),
    enabled: period !== null,
    // Coming back after a sale must show it.
    staleTime: 0,
    placeholderData: keepPreviousData,
    retry: false,
  })
  useReportError(query.error)
  const main = METRICS.find((metric) => metric.sort === sort.value)!

  return (
    <ReportPage
      title="Productos"
      description="Lo que vendió cada producto, menos lo que devolvieron."
      actions={
        <ReportActions
          dates={dates}
          onPeriod={(from, to) =>
            update({ date_from: from, date_to: to, page: null })
          }
          fileUrl={
            period && query.data?.total
              ? reportFileUrl('products', period, sort.value)
              : null
          }
        />
      }
    >
      <ToggleGroup
        aria-label="Ordenar por"
        className="max-sm:w-full"
        value={[sort.value]}
        onValueChange={([next]) => {
          const picked = SORTS.find((s) => s.value === next)
          if (picked) update({ orden: picked.param, page: null })
        }}
      >
        {SORTS.map((option) => (
          <ToggleGroupItem
            key={option.value}
            value={option.value}
            variant="outline"
            className="h-10 bg-card px-3 max-md:h-11 max-sm:flex-1 max-sm:px-1 max-sm:text-[13px] aria-pressed:border-monte aria-pressed:bg-monte-tint aria-pressed:text-monte"
          >
            {option.label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      <ReportList
        query={query}
        page={page}
        onPage={(next) => update({ page: next > 1 ? String(next) : null })}
        badPeriod={!period}
        onResetPeriod={() =>
          update({ date_from: null, date_to: null, page: null })
        }
        empty={
          <ReportBlank title="Nada vendido en estas fechas">
            Elige otro periodo para ver qué productos se movieron.
          </ReportBlank>
        }
      >
        {(rows) => (
          <ReportTable
            caption="Productos vendidos en el periodo"
            rows={rows}
            columns={COLUMNS}
            main={main}
            details={(row) => (
              <span className="grid w-full grid-cols-2 gap-x-3">
                {METRICS.filter((metric) => metric !== main).map((metric) => (
                  <span
                    key={metric.label}
                    className={cn(metric.bad?.(row) && 'text-destructive')}
                  >
                    {metric.shortLabel} {metric.value(row)}
                  </span>
                ))}
              </span>
            )}
          />
        )}
      </ReportList>
    </ReportPage>
  )
}
