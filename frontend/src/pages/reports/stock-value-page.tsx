import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { ReportList } from '@/components/reports/report-list'
import {
  CARD,
  ReportActions,
  ReportBlank,
  ReportGate,
  ReportPage,
} from '@/components/reports/report-parts'
import { type Column, ReportTable } from '@/components/reports/report-table'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { usePeriod, useReportError } from '@/hooks/use-report'
import { paging, stockLabel, wholeCop } from '@/lib/reports'
import { cn } from '@/lib/utils'
import {
  getStockValue,
  type ProductStock,
  reportFileUrl,
  type StockValue,
} from '@/providers/reports-provider'

const isNegative = (row: ProductStock) => row.on_hand.startsWith('-')
const VALUE: Column<ProductStock> = {
  label: 'Valor al costo',
  value: (row) => wholeCop(row.value_cents),
  strong: true,
}
const COLUMNS: Column<ProductStock>[] = [
  {
    label: 'Existencias',
    value: (row) => stockLabel(row.on_hand, row.base_unit),
    bad: isNegative,
  },
  VALUE,
]

export function StockValueReportPage() {
  return (
    <ReportGate title="Inventario">
      <Stock />
    </ReportGate>
  )
}

function Stock() {
  const { page, update } = usePeriod()
  const query = useQuery({
    queryKey: ['reports', 'stock', page],
    queryFn: () => getStockValue(paging(page)),
    // Coming back after a sale must show it.
    staleTime: 0,
    placeholderData: keepPreviousData,
    retry: false,
  })
  useReportError(query.error)
  const hasStock = Boolean(query.data?.total)

  return (
    <ReportPage
      title="Inventario"
      description="Lo que tienes hoy, a su costo promedio."
      actions={
        <ReportActions
          fileUrl={hasStock ? reportFileUrl('stock-value') : null}
        />
      }
    >
      {hasStock && <Totals totals={query.data!.totals} />}
      <ReportList
        query={query}
        page={page}
        onPage={(next) => update({ page: next > 1 ? String(next) : null })}
        empty={
          <ReportBlank
            title="Aún no tienes existencias"
            action={
              <Button
                size="lg"
                nativeButton={false}
                render={<Link to="/compras/nueva" />}
              >
                Registrar una compra
              </Button>
            }
          >
            Cuando registres una compra, aquí verás cuánto vale tu inventario.
          </ReportBlank>
        }
      >
        {(rows) => (
          <ReportTable
            caption="Existencias valorizadas al costo promedio"
            rows={rows}
            columns={COLUMNS}
            main={VALUE}
            badge={(row) => (
              <>
                {row.expired_cents > 0 && (
                  <Badge variant="destructive">
                    {wholeCop(row.expired_cents)} vencidos
                  </Badge>
                )}
                {/* A product may have stock in one place and be below zero
                    in another. That cost is not part of its value. */}
                {row.negative_cents < 0 ? (
                  <Badge variant="destructive" className="tabular-nums">
                    En negativo {wholeCop(row.negative_cents)}
                  </Badge>
                ) : (
                  isNegative(row) && (
                    <Badge variant="destructive">Negativo</Badge>
                  )
                )}
              </>
            )}
            details={(row) => (
              <span>{stockLabel(row.on_hand, row.base_unit)}</span>
            )}
          />
        )}
      </ReportList>
    </ReportPage>
  )
}

function Totals({ totals }: { totals: StockValue['totals'] }) {
  const cards = [
    {
      label: 'Valor del inventario',
      cents: totals.value_cents,
      note: 'Incluye los lotes vencidos',
      bad: false,
    },
    {
      label: 'En lotes vencidos',
      cents: totals.expired_cents,
      note: 'Ya no se pueden vender',
      bad: totals.expired_cents > 0,
    },
    {
      label: 'Vendido sin existencias',
      cents: Math.abs(totals.negative_cents),
      note: 'No está sumado en el valor',
      bad: totals.negative_cents < 0,
    },
  ]
  return (
    <dl className="grid gap-4 sm:grid-cols-3">
      {cards.map((card) => (
        <div key={card.label} className={cn(CARD, 'p-5 max-sm:p-4')}>
          <dt className="text-[13px] font-semibold text-muted-foreground">
            {card.label}
          </dt>
          <dd>
            <p
              className={cn(
                'mt-1 text-2xl font-extrabold break-all',
                card.bad && 'text-destructive',
              )}
            >
              {wholeCop(card.cents)}
            </p>
            <p className="text-xs text-muted-foreground">{card.note}</p>
          </dd>
        </div>
      ))}
    </dl>
  )
}
