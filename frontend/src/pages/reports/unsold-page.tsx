import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { AllStockHealthyIllustration } from '@/components/brand/inventory-illustrations'
import { ReportList } from '@/components/reports/report-list'
import {
  ReportActions,
  ReportBlank,
  ReportGate,
  ReportPage,
} from '@/components/reports/report-parts'
import { type Column, ReportTable } from '@/components/reports/report-table'
import { usePeriod, useReportError } from '@/hooks/use-report'
import { dateInColombia, formatShortDate } from '@/lib/dates'
import { paging, stockLabel, wholeCop } from '@/lib/reports'
import {
  getUnsoldProducts,
  reportFileUrl,
  type UnsoldProduct,
} from '@/providers/reports-provider'

const lastSale = (row: UnsoldProduct) =>
  row.last_sold_at ? formatShortDate(dateInColombia(row.last_sold_at)) : 'Nunca'
const VALUE: Column<UnsoldProduct> = {
  label: 'Valor al costo',
  value: (row) => wholeCop(row.value_cents),
  strong: true,
}
const COLUMNS: Column<UnsoldProduct>[] = [
  { label: 'Quedan', value: (row) => stockLabel(row.on_hand, row.base_unit) },
  VALUE,
  { label: 'Última venta', value: lastSale },
]

export function UnsoldReportPage() {
  return (
    <ReportGate title="Sin ventas">
      <Unsold />
    </ReportGate>
  )
}

function Unsold() {
  const { period, dates, page, update } = usePeriod()
  const query = useQuery({
    queryKey: ['reports', 'unsold', period, page],
    queryFn: () => getUnsoldProducts(period!, paging(page)),
    enabled: period !== null,
    // Coming back after a sale must show it.
    staleTime: 0,
    placeholderData: keepPreviousData,
    retry: false,
  })
  useReportError(query.error)

  return (
    <ReportPage
      title="Sin ventas"
      description="Productos con existencias que nadie compró en este periodo."
      actions={
        <ReportActions
          dates={dates}
          onPeriod={(from, to) =>
            update({ date_from: from, date_to: to, page: null })
          }
          fileUrl={
            period && query.data?.total
              ? reportFileUrl('unsold-products', period)
              : null
          }
        />
      }
    >
      <ReportList
        query={query}
        page={page}
        onPage={(next) => update({ page: next > 1 ? String(next) : null })}
        badPeriod={!period}
        onResetPeriod={() =>
          update({ date_from: null, date_to: null, page: null })
        }
        empty={
          <ReportBlank
            illustration={<AllStockHealthyIllustration />}
            title="Nada se quedó quieto"
          >
            Todo lo que tiene existencias se vendió al menos una vez en estas
            fechas.
          </ReportBlank>
        }
      >
        {(rows) => (
          <ReportTable
            caption="Productos con existencias y sin ventas en el periodo"
            rows={rows}
            columns={COLUMNS}
            main={VALUE}
            details={(row) => (
              <>
                <span>Quedan {stockLabel(row.on_hand, row.base_unit)}</span>
                <span>Última venta: {lastSale(row)}</span>
              </>
            )}
          />
        )}
      </ReportList>
    </ReportPage>
  )
}
