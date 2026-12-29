import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { SearchIcon } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { RowRope } from '@/components/brand/row-rope'
import { EmptySalesIllustration } from '@/components/brand/sales-illustrations'
import { DateFilter } from '@/components/purchasing/date-filter'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import { NoMatchPurchasesIllustration } from '@/components/purchasing/purchasing-illustrations'
import { ReceiptSheet } from '@/components/sales/receipt-sheet'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useElementWidth } from '@/hooks/use-element-width'
import { useUrlFilters } from '@/hooks/use-url-filters'
import { isValidUuid, parseValidCalendarDate } from '@/lib/kardex'
import { formatCop } from '@/lib/money'
import { formatSaleTime } from '@/lib/receipt'
import type { Principal } from '@/providers/auth-provider'
import { listSales } from '@/providers/sales-provider'

const PAGE_SIZE = 50

export function SalesPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Ventas · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'warehouse') {
    return (
      <RestrictedAccess title="Sin acceso a las ventas">
        Tu rol no puede consultar ventas ni reimprimir tiquetes.
      </RestrictedAccess>
    )
  }
  return <Sales cashier={user.role === 'cashier'} />
}

const lines = (count: number) =>
  `${count} ${count === 1 ? 'producto' : 'productos'}`

/** Why the list has no rows, and the way out. */
export function SalesEmpty({
  cashier,
  filtered,
  pastEnd,
  onClear,
  onFirstPage,
}: {
  cashier: boolean
  filtered: boolean
  /** A page after the last one. */
  pastEnd: boolean
  onClear: () => void
  onFirstPage: () => void
}) {
  let title = cashier
    ? 'Todavía no tienes ventas registradas'
    : 'Todavía no hay ventas'
  let text = cashier
    ? 'Cuando registres una venta, aquí podrás reimprimir su tiquete.'
    : 'Aquí vas a encontrar cada venta para reimprimir su tiquete.'
  let action: { label: string; run: () => void } | null = null
  if (pastEnd) {
    title = 'Esta página no tiene ventas'
    text = 'La lista termina antes. Vuelve al comienzo para verlas.'
    action = { label: 'Ir a la primera página', run: onFirstPage }
  } else if (filtered) {
    title = 'No encontramos esas ventas'
    text = 'Prueba con otro número u otro rango de fechas.'
    action = { label: 'Limpiar filtros', run: onClear }
  }

  return (
    <div className="kx-blank">
      {filtered || pastEnd ? (
        <NoMatchPurchasesIllustration />
      ) : (
        <EmptySalesIllustration />
      )}
      <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
        {title}
      </h2>
      <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">{text}</p>
      {action && (
        <Button
          variant="outline"
          size="lg"
          className="mt-4"
          onClick={action.run}
        >
          {action.label}
        </Button>
      )}
    </div>
  )
}

function Sales({ cashier }: { cashier: boolean }) {
  // The API sends no totals to cashiers: a session's would give its closing away.
  const showTotals = !cashier
  const openerRef = useRef<HTMLElement | null>(null)
  const { params, page, update, search, input, setInput } =
    useUrlFilters('numero')
  const { mutate: checkError } = useOnError()
  const [tableRef, tableWidth] = useElementWidth<HTMLTableElement>()
  const number = /^[1-9]\d{0,14}$/.test(search) ? Number(search) : null
  const from = parseValidCalendarDate(params.get('date_from'))
  const to = parseValidCalendarDate(params.get('date_to'))
  const rawSale = params.get('venta')
  const saleId = isValidUuid(rawSale) ? rawSale : null

  // Only a hand-edited URL gets here: the date filter keeps the range in order.
  const badRange = Boolean(from && to && from > to)

  const { data, isPending, isError, error, refetch } = useQuery({
    queryKey: ['sales', number, from, to, page],
    queryFn: () =>
      listSales({
        ...(number ? { sale_number: number } : {}),
        ...(from ? { date_from: from } : {}),
        ...(to ? { date_to: to } : {}),
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    enabled: !badRange,
    retry: false,
  })
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const items = data?.items ?? []
  const filtered = Boolean(number || from || to) || badRange
  const open = (id: string, opener: HTMLElement | null) => {
    openerRef.current = opener
    update({ venta: id }, { replace: false })
  }
  const clear = () => {
    setInput('')
    update({ numero: null, date_from: null, date_to: null, page: null })
  }
  const headers = ['Venta', 'Fecha', 'Cajero', 'Caja', 'Productos']

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 px-4 py-6 sm:px-5">
      <div>
        <h1 className="text-xl font-extrabold tracking-tight text-foreground">
          Ventas
        </h1>
        {cashier && (
          <p className="mt-1 text-sm text-muted-foreground">
            Aquí aparecen las ventas que registraste para consultarlas o
            reimprimir su tiquete.
          </p>
        )}
      </div>

      <search className="flex flex-wrap items-center gap-2.5 rounded-xl border border-border bg-card p-3 shadow-2xs">
        <div className="relative min-w-0 flex-1 basis-56">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            name="numero"
            inputMode="numeric"
            aria-label="Buscar por número de venta"
            placeholder="N.º de venta…"
            autoComplete="off"
            maxLength={15}
            value={input}
            onChange={(e) =>
              setInput(e.target.value.replace(/\D/g, '').replace(/^0+/, ''))
            }
            className="h-10 pl-9 tabular-nums max-md:h-11"
          />
        </div>
        <DateFilter
          from={from}
          to={to}
          onChange={(nextFrom, nextTo) =>
            update({
              date_from: nextFrom || null,
              date_to: nextTo || null,
              page: null,
            })
          }
        />
      </search>

      <div className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
        {isError ? (
          <LoadError
            title="No pudimos cargar las ventas"
            onRetry={() => void refetch()}
          />
        ) : isPending && !badRange ? (
          <ListSkeleton />
        ) : items.length === 0 ? (
          <SalesEmpty
            cashier={cashier}
            filtered={filtered}
            pastEnd={page > 1 && (data?.total ?? 0) > 0}
            onClear={clear}
            onFirstPage={() => update({ page: null })}
          />
        ) : (
          <>
            <div className="hidden lg:block">
              <table
                ref={tableRef}
                className="w-full border-separate border-spacing-0 text-sm"
              >
                <caption className="sr-only">Historial de ventas</caption>
                <thead>
                  <tr className="bg-background/60 text-left text-xs font-semibold text-muted-foreground">
                    {headers.map((h) => (
                      <th
                        key={h}
                        scope="col"
                        className="border-b border-border px-4 py-2.5"
                      >
                        {h}
                      </th>
                    ))}
                    {showTotals && (
                      <th
                        scope="col"
                        className="border-b border-border px-4 py-2.5 pr-6 text-right"
                      >
                        Total
                      </th>
                    )}
                  </tr>
                </thead>
                <tbody>
                  {items.map((s) => (
                    <tr
                      key={s.id}
                      className="k-row cursor-pointer"
                      data-selected={saleId === s.id || undefined}
                      onClick={(e) =>
                        open(s.id, e.currentTarget.querySelector('button'))
                      }
                    >
                      <td className="relative h-[53px] border-b border-border/60 px-4 font-semibold tabular-nums">
                        <RowRope w={tableWidth} h={53} />
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            open(s.id, e.currentTarget)
                          }}
                          aria-label={`Ver tiquete de la venta ${s.sale_number}`}
                          className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
                        >
                          {s.sale_number}
                        </button>
                      </td>
                      <td className="border-b border-border/60 px-4 whitespace-nowrap tabular-nums">
                        {formatSaleTime(s.occurred_at)}
                      </td>
                      <td className="border-b border-border/60 px-4">
                        {s.cashier_name}
                      </td>
                      <td className="border-b border-border/60 px-4 text-muted-foreground">
                        {s.register_code}
                      </td>
                      <td className="border-b border-border/60 px-4 text-muted-foreground tabular-nums">
                        {s.line_count}
                      </td>
                      {showTotals && (
                        <td className="border-b border-border/60 px-4 pr-6 text-right font-semibold whitespace-nowrap tabular-nums">
                          {formatCop(s.total_cents ?? 0)}
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <ul className="divide-y divide-border lg:hidden">
              {items.map((s) => (
                <li key={s.id}>
                  <button
                    type="button"
                    onClick={(e) => open(s.id, e.currentTarget)}
                    className="flex w-full flex-col gap-1 px-4 py-3 text-left active:bg-background"
                  >
                    <span className="flex w-full items-baseline justify-between gap-3 font-semibold tabular-nums">
                      <span>Venta {s.sale_number}</span>
                      {showTotals && <span>{formatCop(s.total_cents ?? 0)}</span>}
                    </span>
                    <span className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground tabular-nums">
                      <span>{formatSaleTime(s.occurred_at)}</span>
                      <span>{s.cashier_name}</span>
                      <span>{lines(s.line_count)}</span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </>
        )}
        {items.length > 0 && (
          <Pager
            page={page}
            total={data?.total ?? 0}
            pageSize={PAGE_SIZE}
            onPageChange={(next) =>
              update({ page: next > 1 ? String(next) : null })
            }
          />
        )}
      </div>

      <ReceiptSheet
        saleId={saleId}
        openerRef={openerRef}
        onClose={() => update({ venta: null })}
      />
    </div>
  )
}
