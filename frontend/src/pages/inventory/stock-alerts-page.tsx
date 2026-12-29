import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQueries, useQuery } from '@tanstack/react-query'
import { type ReactNode, useEffect } from 'react'
import { Link, useSearchParams } from 'react-router'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import {
  AllStockHealthyIllustration,
  NoMinimumsIllustration,
} from '@/components/brand/inventory-illustrations'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { dateInColombia, formatShortDate, todayInColombia } from '@/lib/dates'
import { formatMarginDay, parseQtyToMilli } from '@/lib/kardex'
import { type BaseUnit, getBaseUnitShortLabel } from '@/lib/money'
import { formatMilli } from '@/lib/stock'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  getLowStock,
  getNegativeStock,
  getPurchaseDetail,
  getStockAlerts,
  type LowStockList,
  type NegativeStockList,
  type PurchaseDetail,
} from '@/providers/inventory-provider'

const PAGE_SIZE = 50

type Tab = 'negativo' | 'bajo'

export function StockAlertsPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Alertas de stock · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'cashier') return <InventoryForbidden />
  return <Alerts />
}

export function InventoryForbidden() {
  return (
    <RestrictedAccess title="Sin acceso al inventario">
      Solo propietario, administrador o bodega pueden revisar y ajustar el
      inventario.
    </RestrictedAccess>
  )
}

function quantity(raw: string, unit: string): string {
  return `${formatMilli(parseQtyToMilli(raw))} ${getBaseUnitShortLabel(unit as BaseUnit)}`
}

function Alerts() {
  const { mutate: checkError } = useOnError()
  const [params, setParams] = useSearchParams()
  const tab: Tab = params.get('tab') === 'bajo' ? 'bajo' : 'negativo'
  const rawPage = Number(params.get('page') ?? '1')
  const page = Number.isInteger(rawPage) && rawPage > 0 ? rawPage : 1
  const paging = { limit: PAGE_SIZE, offset: (page - 1) * PAGE_SIZE }

  const alerts = useQuery({
    queryKey: ['stock-alerts'],
    queryFn: getStockAlerts,
    retry: false,
  })
  const negative = useQuery({
    queryKey: ['negative-stock', page],
    queryFn: () => getNegativeStock(paging),
    enabled: tab === 'negativo',
    retry: false,
  })
  const low = useQuery({
    queryKey: ['low-stock', page],
    queryFn: () => getLowStock(paging),
    enabled: tab === 'bajo',
    retry: false,
  })
  const list = tab === 'negativo' ? negative : low
  const error = alerts.error ?? list.error

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const total = list.data?.total
  useEffect(() => {
    // The last alert of a later page was solved.
    if (total === undefined || page === 1) return
    const last = Math.max(1, Math.ceil(total / PAGE_SIZE))
    if (page > last) {
      setParams({ tab, ...(last > 1 ? { page: String(last) } : {}) }, { replace: true })
    }
  }, [total, page, tab, setParams])

  if (getCatalogErrorStatus(error) === 403) return <InventoryForbidden />

  const select = (next: Tab) => setParams({ tab: next }, { replace: true })
  const counts = alerts.data

  let body: ReactNode
  if ((list.isError && !list.data) || (alerts.isError && !counts)) {
    body = (
      <LoadError
        title="No pudimos cargar las alertas"
        onRetry={() => {
          void alerts.refetch()
          void list.refetch()
        }}
      />
    )
  } else if (!list.data || !counts) {
    body = <ListSkeleton />
  } else if (tab === 'negativo') {
    body =
      negative.data!.total === 0 ? (
        <Empty
          illustration={<AllStockHealthyIllustration />}
          title="Todo al día, nada en negativo"
        >
          Ningún producto tiene existencias por debajo de cero.
        </Empty>
      ) : (
        <NegativeTable items={negative.data!.items} />
      )
  } else if (counts.products_with_min_stock === 0) {
    body = (
      <Empty
        illustration={<NoMinimumsIllustration />}
        title="Aún no has definido mínimos"
        action={
          <Button
            size="lg"
            className="mt-4"
            nativeButton={false}
            render={<Link to="/catalogo/productos" />}
          >
            Ir a productos
          </Button>
        }
      >
        Configura un stock mínimo en tus productos para avisarte antes de que se
        agoten.
      </Empty>
    )
  } else {
    body =
      low.data!.total === 0 ? (
        <Empty
          illustration={<AllStockHealthyIllustration />}
          title="Nada por agotarse"
        >
          Todos los productos con mínimo configurado están por encima del
          umbral.
        </Empty>
      ) : (
        <LowTable items={low.data!.items} />
      )
  }

  return (
    <div className="mx-auto max-w-[1100px] px-4 py-4 sm:px-6">
      <h1 className="mb-3 text-xl font-extrabold tracking-tight">
        Alertas de stock
      </h1>
      <div className="kx-tabs" role="group" aria-label="Tipo de alerta">
        <button
          type="button"
          className="kx-tab"
          aria-pressed={tab === 'negativo'}
          onClick={() => select('negativo')}
        >
          <span>En negativo</span>
          <b>{counts?.negative_count ?? ''}</b>
        </button>
        <span className="flex h-10 items-center px-2.5">
          <HelpNotePopover title="¿Por qué hay negativos?">
            Vendiste antes de registrar la factura. Registra la compra primero y
            no dupliques stock.
          </HelpNotePopover>
        </span>
        <button
          type="button"
          className="kx-tab"
          aria-pressed={tab === 'bajo'}
          onClick={() => select('bajo')}
        >
          <span>Stock bajo</span>
          <b>{counts?.low_count ?? ''}</b>
        </button>
      </div>
      <div className="overflow-hidden rounded-xl rounded-tl-none border border-border bg-card">
        {body}
        {list.data && (
          <Pager
            page={page}
            total={list.data.total}
            pageSize={PAGE_SIZE}
            onPageChange={(next) => setParams({ tab, page: String(next) })}
          />
        )}
      </div>
    </div>
  )
}

function Empty({
  illustration,
  title,
  children,
  action,
}: {
  illustration: ReactNode
  title: string
  children: ReactNode
  action?: ReactNode
}) {
  return (
    <div className="kx-blank">
      {illustration}
      <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
        {title}
      </h2>
      <p className="mt-1 max-w-[46ch] text-sm text-pretty text-muted-foreground">
        {children}
      </p>
      {action}
    </div>
  )
}

// Cards below 640px, a table above: cells stack and keep their own labels.
const tableClass = 'w-full text-sm max-sm:block'
const headClass =
  'border-b border-border text-left text-xs text-muted-foreground max-sm:sr-only'
const bodyClass = 'max-sm:block'
const rowClass =
  'border-b border-border last:border-0 max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto] max-sm:gap-x-3 max-sm:gap-y-1.5 max-sm:p-4'
const cellClass = 'px-4 py-3 align-middle max-sm:p-0'
const actionsClass =
  'px-4 py-3 text-right max-sm:col-span-2 max-sm:flex max-sm:gap-2 max-sm:p-0 max-sm:pt-1'

function ProductLink({ id, name }: { id: string; name: string }) {
  return (
    <Link
      to={`/catalogo/productos/${id}/kardex`}
      className="font-semibold break-words text-foreground hover:text-monte hover:underline"
    >
      {name}
    </Link>
  )
}

function ActionLink({
  to,
  children,
  primary = false,
}: {
  to: string
  children: ReactNode
  primary?: boolean
}) {
  return (
    <Button
      variant={primary ? 'default' : 'outline'}
      className="h-10 max-sm:flex-1 sm:ml-2"
      nativeButton={false}
      render={<Link to={to} />}
    >
      {children}
    </Button>
  )
}

function NegativeTable({ items }: { items: NegativeStockList['items'] }) {
  const today = todayInColombia()
  const severalLocations = new Set(items.map((i) => i.location_id)).size > 1
  // The list names the purchase but not its invoice number.
  const ids = [
    ...new Set(items.flatMap((i) => i.last_purchase?.purchase_id ?? [])),
  ]
  const purchases = useQueries({
    queries: ids.map((id) => ({
      queryKey: ['purchase-detail', id],
      queryFn: () => getPurchaseDetail(id),
      staleTime: 60_000,
      retry: false,
    })),
    combine: (results) =>
      new Map<string, PurchaseDetail>(
        results.flatMap((r) => (r.data ? [[r.data.id, r.data] as const] : [])),
      ),
  })

  return (
    <table className={tableClass}>
      <caption className="sr-only">Productos con existencias en negativo</caption>
      <thead className={headClass}>
        <tr>
          <th scope="col" className="px-4 py-2.5">Producto</th>
          <th scope="col" className="px-4 py-2.5 text-right">Hay</th>
          <th scope="col" className="px-4 py-2.5">Desde</th>
          <th scope="col" className="px-4 py-2.5">Última compra</th>
          <th scope="col" className="px-4 py-2.5">
            <span className="sr-only">Acciones</span>
          </th>
        </tr>
      </thead>
      <tbody className={bodyClass}>
        {items.map((item) => {
          const last = item.last_purchase
          const invoice = last
            ? purchases.get(last.purchase_id)?.supplier_invoice_number
            : undefined
          const day = item.since ? dateInColombia(item.since) : null
          return (
            <tr
              key={`${item.product_id}:${item.location_id}`}
              className={rowClass}
            >
              <td className={cellClass}>
                <ProductLink id={item.product_id} name={item.product_name} />
                {!item.is_active && (
                  <Badge variant="outline" className="ml-2">
                    Inactivo
                  </Badge>
                )}
                {severalLocations && (
                  <p className="text-xs text-muted-foreground">
                    {item.location_name}
                  </p>
                )}
              </td>
              <td className={`${cellClass} text-right font-bold whitespace-nowrap text-destructive tabular-nums`}>
                {quantity(item.quantity, item.base_unit)}
              </td>
              <td className={`${cellClass} text-muted-foreground max-sm:col-span-2 max-sm:text-xs`}>
                <span className="sm:hidden">Desde: </span>
                {!day
                  ? 'Sin dato'
                  : day.slice(0, 4) === today.slice(0, 4)
                    ? formatMarginDay(day, today)
                    : formatShortDate(day)}
              </td>
              <td className={`${cellClass} max-sm:col-span-2 max-sm:text-xs`}>
                <span className="sm:hidden">Última compra: </span>
                {last ? (
                  <Link
                    to={`/compras?compra=${last.purchase_id}`}
                    className="underline-offset-4 hover:underline"
                  >
                    {invoice ? `Factura ${invoice} · ` : ''}
                    {formatShortDate(last.purchased_on)} · {last.supplier_name}
                  </Link>
                ) : (
                  <span className="text-muted-foreground">
                    Sin compras registradas
                  </span>
                )}
              </td>
              <td className={actionsClass}>
                <ActionLink
                  primary
                  to={`/compras/nueva?producto=${item.product_id}`}
                >
                  Registrar compra
                </ActionLink>
                <ActionLink
                  to={`/inventario/conteo?producto=${item.product_id}`}
                >
                  Contar
                </ActionLink>
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

function LowTable({ items }: { items: LowStockList['items'] }) {
  return (
    <table className={tableClass}>
      <caption className="sr-only">Productos en su mínimo o por debajo</caption>
      <thead className={headClass}>
        <tr>
          <th scope="col" className="px-4 py-2.5">Producto</th>
          <th scope="col" className="px-4 py-2.5 text-right">Queda</th>
          <th scope="col" className="px-4 py-2.5 text-right">Mínimo</th>
          <th scope="col" className="px-4 py-2.5">
            <span className="sr-only">Acciones</span>
          </th>
        </tr>
      </thead>
      <tbody className={bodyClass}>
        {items.map((item) => (
          <tr
            key={item.product_id}
            className={`${rowClass} max-sm:grid-cols-[minmax(0,1fr)_auto_auto]`}
          >
            <td className={cellClass}>
              <ProductLink id={item.product_id} name={item.product_name} />
              {parseQtyToMilli(item.expired) > 0n && (
                <p className="text-xs text-muted-foreground">
                  {formatMilli(parseQtyToMilli(item.expired))} vencidas no
                  cuentan
                </p>
              )}
            </td>
            <td className={`${cellClass} text-right font-bold whitespace-nowrap tabular-nums`}>
              <span className="mr-1 text-xs font-normal text-muted-foreground sm:hidden">
                Queda
              </span>
              {quantity(item.sellable, item.base_unit)}
            </td>
            <td className={`${cellClass} text-right whitespace-nowrap tabular-nums text-muted-foreground`}>
              <span className="mr-1 text-xs sm:hidden">Mín.</span>
              {quantity(item.min_stock, item.base_unit)}
            </td>
            <td className={`${actionsClass} max-sm:col-span-3`}>
              <ActionLink
                primary
                to={`/compras/nueva?producto=${item.product_id}`}
              >
                Registrar compra
              </ActionLink>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
