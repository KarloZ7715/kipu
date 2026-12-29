import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { PlusIcon, SearchIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { RowRope } from '@/components/brand/row-rope'
import { PurchaseDetailSheet } from '@/components/inventory/purchase-detail-sheet'
import { DateFilter } from '@/components/purchasing/date-filter'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import { PurchasingForbidden } from '@/components/purchasing/purchasing-forbidden'
import {
  EmptyPurchasesIllustration,
  NoMatchPurchasesIllustration,
} from '@/components/purchasing/purchasing-illustrations'
import { SupplierCombobox } from '@/components/purchasing/supplier-combobox'
import { LoadError } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useElementWidth } from '@/hooks/use-element-width'
import { useUrlFilters } from '@/hooks/use-url-filters'
import { formatShortDate } from '@/lib/dates'
import { isValidUuid, parseValidCalendarDate } from '@/lib/kardex'
import { formatCop } from '@/lib/money'
import { cn } from '@/lib/utils'
import type { Principal } from '@/providers/auth-provider'
import {
  getSupplier,
  listPurchases,
  type Purchase,
} from '@/providers/purchasing-provider'

const PAGE_SIZE = 50

export function PurchasesPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Compras · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'cashier') return <PurchasingForbidden />
  return (
    <Purchases
      canReverse={user.role === 'owner' || user.role === 'admin'}
    />
  )
}

function Invoice({ purchase }: { purchase: Purchase }) {
  return purchase.supplier_invoice_number ? (
    <span className="font-mono text-[13px] break-all">
      {purchase.supplier_invoice_number}
    </span>
  ) : (
    <span className="text-muted-foreground">Sin factura</span>
  )
}

function Purchases({ canReverse }: { canReverse: boolean }) {
  const { params, page, update, search, input, setInput } = useUrlFilters('factura')
  const { mutate: checkError } = useOnError()
  const rawSupplier = params.get('proveedor')
  const supplierId = isValidUuid(rawSupplier) ? rawSupplier! : ''
  const from = parseValidCalendarDate(params.get('date_from'))
  const to = parseValidCalendarDate(params.get('date_to'))
  const rawPurchase = params.get('compra')
  const purchaseId = isValidUuid(rawPurchase) ? rawPurchase : null
  const [tableRef, tableWidth] = useElementWidth<HTMLTableElement>()
  const [pickedName, setPickedName] = useState('')

  const { data: supplier } = useQuery({
    queryKey: ['supplier', supplierId],
    queryFn: () => getSupplier(supplierId),
    enabled: Boolean(supplierId),
    placeholderData: undefined,
    retry: false,
  })

  // Only a hand-edited URL gets here: the date filter keeps the range in order.
  const badRange = Boolean(from && to && from > to)

  const { data, isPending, isError, error, refetch } = useQuery({
    queryKey: ['purchases', search, supplierId, from, to, page],
    queryFn: () =>
      listPurchases({
        ...(search ? { invoice_number: search } : {}),
        ...(supplierId ? { supplier_id: supplierId } : {}),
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
  const pastLastPage =
    page > 1 && Boolean(data?.total) && page > Math.ceil(data!.total / PAGE_SIZE)
  const filtered = Boolean(search || supplierId || from || to)
  const open = (id: string) => update({ compra: id }, { replace: false })
  const clear = () => {
    setInput('')
    update({
      factura: null,
      proveedor: null,
      date_from: null,
      date_to: null,
      page: null,
    })
  }

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 px-4 py-6 sm:px-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-extrabold tracking-tight text-foreground">
          Compras
        </h1>
        <Button
          nativeButton={false}
          render={<Link to="/compras/nueva" />}
          className="h-10 max-md:h-11"
        >
          <PlusIcon data-icon="inline-start" />
          Nueva compra
        </Button>
      </div>

      <search className="flex flex-wrap items-center gap-2.5 rounded-xl border border-border bg-card p-3 shadow-2xs">
        <div className="relative min-w-0 flex-1 basis-56">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            name="factura"
            aria-label="Buscar por número de factura"
            placeholder="N.º de factura…"
            autoComplete="off"
            spellCheck={false}
            maxLength={64}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            className="h-10 pl-9 font-mono max-md:h-11"
          />
        </div>
        <label htmlFor="purchases-supplier" className="sr-only">
          Proveedor
        </label>
        <SupplierCombobox
          id="purchases-supplier"
          placeholder="Todos los proveedores"
          className="w-full sm:w-60"
          value={
            supplierId
              ? { id: supplierId, name: supplier?.name ?? pickedName }
              : null
          }
          onChange={(s) => {
            setPickedName(s?.name ?? '')
            update({ proveedor: s?.id ?? null, page: null })
          }}
        />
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
        {badRange || pastLastPage ? (
          <div className="kx-blank" role="alert">
            <h2 className="font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
              {badRange
                ? 'La fecha inicial es posterior a la final'
                : 'Esa página no existe'}
            </h2>
            <Button
              variant="outline"
              size="lg"
              className="mt-4"
              onClick={badRange ? clear : () => update({ page: null })}
            >
              {badRange ? 'Limpiar filtros' : 'Ir a la página 1'}
            </Button>
          </div>
        ) : isError ? (
          <LoadError
            title="No pudimos cargar las compras"
            onRetry={() => refetch()}
          />
        ) : isPending ? (
          <ListSkeleton />
        ) : items.length === 0 ? (
          <div className="kx-blank">
            {filtered || page > 1 ? (
              <>
                <NoMatchPurchasesIllustration />
                <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
                  No encontramos esas compras
                </h2>
                <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
                  Prueba con otro rango de fechas, proveedor o número de
                  factura.
                </p>
                <Button
                  variant="outline"
                  size="lg"
                  className="mt-4"
                  onClick={clear}
                >
                  Limpiar filtros
                </Button>
              </>
            ) : (
              <>
                <EmptyPurchasesIllustration />
                <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-monte">
                  Tu primera compra va aquí
                </h2>
                <p className="mt-1 max-w-[46ch] text-sm text-muted-foreground">
                  Registra la factura del proveedor y Kipu suma la mercancía a
                  tu inventario.
                </p>
                <Button
                  size="lg"
                  className="mt-4"
                  nativeButton={false}
                  render={<Link to="/compras/nueva" />}
                >
                  Registrar compra
                </Button>
              </>
            )}
          </div>
        ) : (
          <>
            <div className="hidden overflow-x-auto md:block">
              <table
                ref={tableRef}
                className="w-full border-separate border-spacing-0 text-sm"
              >
                <caption className="sr-only">Historial de compras</caption>
                <thead>
                  <tr className="bg-background/60 text-left text-xs font-semibold text-muted-foreground">
                    {['Fecha', 'Proveedor', 'Factura', 'Registró'].map((h) => (
                      <th
                        key={h}
                        scope="col"
                        className="border-b border-border px-4 py-2.5"
                      >
                        {h}
                      </th>
                    ))}
                    <th
                      scope="col"
                      className="border-b border-border px-4 py-2.5 pr-6 text-right"
                    >
                      Total
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((p) => (
                    <tr
                      key={p.id}
                      className="k-row cursor-pointer"
                      data-selected={purchaseId === p.id || undefined}
                      onClick={() => open(p.id)}
                    >
                      <td className="relative h-[53px] border-b border-border/60 px-4 whitespace-nowrap tabular-nums">
                        <RowRope w={tableWidth} h={53} />
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            open(p.id)
                          }}
                          aria-label={`Ver compra de ${p.supplier_name} del ${formatShortDate(p.purchased_on)}`}
                          className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
                        >
                          {formatShortDate(p.purchased_on)}
                        </button>
                      </td>
                      <td className="border-b border-border/60 px-4 font-semibold">
                        {p.supplier_name}
                      </td>
                      <td className="border-b border-border/60 px-4">
                        <Invoice purchase={p} />
                      </td>
                      <td className="border-b border-border/60 px-4 text-muted-foreground">
                        {p.created_by_name}
                      </td>
                      <td className="border-b border-border/60 px-4 pr-6 text-right whitespace-nowrap tabular-nums">
                        {p.status === 'reversed' && (
                          <Badge variant="secondary" className="mr-2">
                            Reversada
                          </Badge>
                        )}
                        <span
                          className={cn(
                            'font-semibold',
                            p.status === 'reversed' && 'text-muted-foreground',
                          )}
                        >
                          {formatCop(p.total_cents)}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <ul className="divide-y divide-border md:hidden">
              {items.map((p) => (
                <li key={p.id}>
                  <button
                    type="button"
                    onClick={() => open(p.id)}
                    className="flex w-full flex-col gap-1 px-4 py-3 text-left active:bg-background"
                  >
                    <span className="flex w-full items-baseline justify-between gap-3">
                      <span className="min-w-0 font-semibold break-words">
                        {p.supplier_name}
                      </span>
                      <span
                        className={cn(
                          'font-semibold whitespace-nowrap tabular-nums',
                          p.status === 'reversed' && 'text-muted-foreground',
                        )}
                      >
                        {formatCop(p.total_cents)}
                      </span>
                    </span>
                    <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
                      <span className="tabular-nums">
                        {formatShortDate(p.purchased_on)}
                      </span>
                      <Invoice purchase={p} />
                      {p.status === 'reversed' && (
                        <Badge variant="secondary">Reversada</Badge>
                      )}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </>
        )}
        {!badRange && !pastLastPage && (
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

      <PurchaseDetailSheet
        purchaseId={purchaseId}
        canReverse={canReverse}
        onClose={() => update({ compra: null })}
      />
    </div>
  )
}
