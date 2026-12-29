import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { type ReactNode, useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import {
  AllStockHealthyIllustration,
  NoMinimumsIllustration,
} from '@/components/brand/inventory-illustrations'
import { AdjustStockDialog } from '@/components/inventory/adjust-stock-dialog'
import { ProductLotsView } from '@/components/inventory/product-lots-view'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { dateInColombia, formatShortDate, todayInColombia } from '@/lib/dates'
import { formatMarginDay, isValidUuid, parseQtyToMilli } from '@/lib/kardex'
import {
  type AlertsTab,
  EXPIRING_WINDOWS,
  expiryDayCopy,
  hasLotsModule,
  parseExpiringWindow,
  resolveAlertsTab,
} from '@/lib/lots'
import { type BaseUnit, getBaseUnitShortLabel } from '@/lib/money'
import { formatMilli } from '@/lib/stock'
import { cn } from '@/lib/utils'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  type ExpiringBatch,
  getExpiringBatches,
  getLowStock,
  getNegativeStock,
  getStockAlerts,
  type LowStockList,
  type NegativeStockList,
} from '@/providers/inventory-provider'

const PAGE_SIZE = 50

export function StockAlertsPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Alertas de stock · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'cashier') return <InventoryForbidden />
  return (
    <Alerts
      canSeeCosts={user.role === 'owner' || user.role === 'admin'}
      lotsEnabled={hasLotsModule(user)}
    />
  )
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

function Alerts({
  canSeeCosts,
  lotsEnabled,
}: {
  canSeeCosts: boolean
  lotsEnabled: boolean
}) {
  const { mutate: checkError } = useOnError()
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  const navigate = useNavigate()
  const rawPage = Number(params.get('page') ?? '1')
  const page = Number.isInteger(rawPage) && rawPage > 0 ? rawPage : 1
  const paging = { limit: PAGE_SIZE, offset: (page - 1) * PAGE_SIZE }
  const within = parseExpiringWindow(params.get('dias'))
  const rawLots = params.get('lotes')
  const lotsOf = rawLots && isValidUuid(rawLots) ? rawLots : null

  const alerts = useQuery({
    queryKey: ['stock-alerts'],
    queryFn: getStockAlerts,
    retry: false,
  })
  const counts = alerts.data
  const showExpiring = lotsEnabled || (counts?.expired_count ?? 0) > 0
  const tab = resolveAlertsTab(params.get('tab'), counts, showExpiring)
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
  // Read on every tab: its total labels "Por vencer".
  const expiringPage = tab === 'vencer' ? page : 1
  const expiring = useQuery({
    queryKey: ['expiring-batches', within.days, expiringPage],
    queryFn: () =>
      getExpiringBatches({
        within_days: within.days,
        include_expired: true,
        limit: PAGE_SIZE,
        offset: (expiringPage - 1) * PAGE_SIZE,
      }),
    enabled: showExpiring,
    retry: false,
  })
  const list =
    tab === 'vencer' ? expiring : tab === 'bajo' ? low : negative
  const error = alerts.error ?? list.error

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  // The tab chosen from the counts stays put when those counts change.
  const unnamed = !params.get('tab')
  useEffect(() => {
    if (!unnamed || !tab) return
    setParams(
      (current) => {
        const next = new URLSearchParams(current)
        next.set('tab', tab)
        return next
      },
      { replace: true, state: location.state },
    )
  }, [unnamed, tab, setParams, location.state])

  const total = list.data?.total
  useEffect(() => {
    // The last alert of a later page was solved.
    if (total === undefined || page === 1) return
    const last = Math.max(1, Math.ceil(total / PAGE_SIZE))
    if (page <= last) return
    setParams(
      (current) => {
        const next = new URLSearchParams(current)
        if (last > 1) next.set('page', String(last))
        else next.delete('page')
        return next
      },
      { replace: true, state: location.state },
    )
  }, [total, page, setParams, location.state])

  if (getCatalogErrorStatus(error) === 403) return <InventoryForbidden />

  const address = (next: AlertsTab, days: number = within.days) => ({
    tab: next,
    ...(next === 'vencer' ? { dias: String(days) } : {}),
  })
  const select = (next: AlertsTab) =>
    setParams(address(next), { replace: true })

  // An entry of its own, so Back closes the panel.
  const openLots = (productId: string) => {
    const next = new URLSearchParams(params)
    next.set('lotes', productId)
    setParams(next, { state: { openedLots: true } })
  }
  const closeLots = () => {
    if ((location.state as { openedLots?: boolean } | null)?.openedLots) {
      void navigate(-1)
      return
    }
    const next = new URLSearchParams(params)
    next.delete('lotes')
    setParams(next, { replace: true })
  }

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
  } else if (!tab || !list.data || !counts) {
    body = <ListSkeleton />
  } else if (tab === 'vencer') {
    body =
      expiring.data!.total === 0 ? (
        <Empty
          illustration={<AllStockHealthyIllustration />}
          title="Nada por vencer"
        >
          Ningún lote con existencias vence en los próximos {within.label}.
        </Empty>
      ) : (
        <ExpiringTable items={expiring.data!.items} onOpenLots={openLots} />
      )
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
        <NegativeTable
          items={negative.data!.items}
          canSeeCosts={canSeeCosts}
        />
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

  const expiringHelp = (
    <HelpNotePopover title="¿Qué hago con esto?">
      Lo vencido ya no se vende: dale de baja. Lo próximo, véndelo primero o
      devuélvelo.
    </HelpNotePopover>
  )

  return (
    <div className="mx-auto max-w-[1100px] px-4 py-4 sm:px-6">
      <h1 className="mb-3 text-xl font-extrabold tracking-tight">
        Alertas de stock
      </h1>
      <div
        className={cn('kx-tabs', showExpiring && 'kx-tabs-tight')}
        role="group"
        aria-label="Tipo de alerta"
      >
        <button
          type="button"
          className="kx-tab"
          aria-pressed={tab === 'negativo'}
          onClick={() => select('negativo')}
        >
          <span>En negativo</span>
          <b>{counts?.negative_count ?? ''}</b>
        </button>
        <span className="flex h-10 items-center px-2.5 max-sm:px-1">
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
        {showExpiring && (
          <>
            <button
              type="button"
              className="kx-tab"
              aria-pressed={tab === 'vencer'}
              onClick={() => select('vencer')}
            >
              <span>Por vencer</span>
              <b>{expiring.data?.total ?? ''}</b>
            </button>
            <span className="flex h-10 items-center px-2.5 max-sm:hidden">
              {expiringHelp}
            </span>
          </>
        )}
      </div>
      <div className="overflow-hidden rounded-xl rounded-tl-none border border-border bg-card">
        {tab === 'vencer' && (
          <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5 max-sm:gap-1.5 max-sm:px-3">
            <span id="expiring-window" className="text-xs font-semibold">
              Vencen en:
            </span>
            <span className="flex sm:hidden">{expiringHelp}</span>
            <div
              role="group"
              aria-labelledby="expiring-window"
              className="flex flex-wrap gap-2 max-sm:gap-1.5"
            >
              {EXPIRING_WINDOWS.map((w) => (
                <button
                  key={w.days}
                  type="button"
                  aria-pressed={w.days === within.days}
                  onClick={() =>
                    setParams(address('vencer', w.days), { replace: true })
                  }
                  className="h-9 rounded-full border border-border px-3.5 text-[13px] whitespace-nowrap aria-pressed:border-monte aria-pressed:bg-monte-tint aria-pressed:font-bold aria-pressed:text-monte max-sm:px-2.5"
                >
                  {w.label}
                </button>
              ))}
            </div>
          </div>
        )}
        {body}
        {tab && list.data && (
          <Pager
            page={page}
            total={list.data.total}
            pageSize={PAGE_SIZE}
            onPageChange={(next) =>
              setParams({ ...address(tab), page: String(next) })
            }
          />
        )}
      </div>

      <Sheet
        open={lotsOf !== null}
        onOpenChange={(open) => {
          if (!open) closeLots()
        }}
      >
        <SheetContent
          side="right"
          className="w-[min(540px,95vw)]! max-w-none! gap-0 p-0"
        >
          {lotsOf && (
            <ProductLotsView
              key={lotsOf}
              productId={lotsOf}
              onBack={closeLots}
              onNavigate={() => {}}
              onTurnedOff={closeLots}
            />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}

function ExpiringTable({
  items,
  onOpenLots,
}: {
  items: ExpiringBatch[]
  onOpenLots: (productId: string) => void
}) {
  const [target, setTarget] = useState<ExpiringBatch | null>(null)
  const [adjustOpen, setAdjustOpen] = useState(false)
  const severalLocations = new Set(items.map((i) => i.location_id)).size > 1
  const sections = [
    {
      title: 'Vencidos',
      tone: 'text-destructive',
      rows: items.filter((i) => i.days_left < 0),
    },
    {
      title: 'Próximos a vencer',
      tone: 'text-maiz-ink',
      rows: items.filter((i) => i.days_left >= 0),
    },
  ].filter((section) => section.rows.length > 0)

  return (
    <>
      <table className={tableClass}>
        <caption className="sr-only">Lotes vencidos o próximos a vencer</caption>
        <thead className={headClass}>
          <tr>
            <th scope="col" className="px-4 py-2.5">Producto y lote</th>
            <th scope="col" className="px-4 py-2.5">Vence</th>
            <th scope="col" className="px-4 py-2.5">Quedan</th>
            <th scope="col" className="px-4 py-2.5">Cantidad</th>
            <th scope="col" className="px-4 py-2.5 text-right">Acción</th>
          </tr>
        </thead>
        {sections.map((section) => (
          <tbody key={section.title} className={bodyClass}>
            <tr className="max-sm:block">
              <th
                scope="rowgroup"
                colSpan={5}
                className={cn(
                  'border-b border-border bg-muted/60 px-4 py-2 text-left text-xs font-bold max-sm:block',
                  section.tone,
                )}
              >
                {section.title}
              </th>
            </tr>
            {section.rows.map((item) => {
              const expired = item.days_left < 0
              return (
                <tr
                  key={`${item.batch_id}:${item.location_id}`}
                  className="border-b border-border last:border-0 max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto] max-sm:gap-x-3 max-sm:gap-y-1 max-sm:p-4"
                >
                  <td className={cn(cellClass, 'max-sm:col-span-1')}>
                    <button
                      type="button"
                      onClick={() => onOpenLots(item.product_id)}
                      className="text-left font-semibold break-words hover:text-monte hover:underline"
                    >
                      {item.product_name}
                    </button>
                    <span className="ml-2 font-mono text-xs text-muted-foreground max-sm:ml-0 max-sm:block">
                      {item.lot_code}
                    </span>
                    {severalLocations && (
                      <p className="text-xs text-muted-foreground">
                        {item.location_name}
                      </p>
                    )}
                  </td>
                  <td
                    className={cn(
                      cellClass,
                      'whitespace-nowrap text-muted-foreground max-sm:row-start-2 max-sm:text-xs',
                    )}
                  >
                    {formatShortDate(item.expires_on)}
                  </td>
                  <td
                    className={cn(
                      cellClass,
                      'font-bold whitespace-nowrap max-sm:row-start-3 max-sm:text-xs',
                      expired
                        ? 'text-destructive'
                        : item.days_left <= 1 && 'text-maiz-ink',
                    )}
                  >
                    {expiryDayCopy(item.days_left)}
                  </td>
                  <td
                    className={cn(
                      cellClass,
                      'font-semibold whitespace-nowrap tabular-nums max-sm:col-start-2 max-sm:row-start-1 max-sm:text-right',
                    )}
                  >
                    {quantity(item.quantity, item.base_unit)}
                  </td>
                  <td className={actionsClass}>
                    {expired ? (
                      <Button
                        className="h-10 max-sm:flex-1"
                        onClick={() => {
                          setTarget(item)
                          setAdjustOpen(true)
                        }}
                      >
                        Dar de baja
                      </Button>
                    ) : (
                      <Button
                        variant="outline"
                        className="h-10 max-sm:flex-1"
                        onClick={() => onOpenLots(item.product_id)}
                      >
                        Ver lotes
                      </Button>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        ))}
      </table>
      {target && (
        <AdjustStockDialog
          key={`${target.batch_id}:${target.location_id}`}
          open={adjustOpen}
          onOpenChange={setAdjustOpen}
          productId={target.product_id}
          preferredLocationId={target.location_id}
          preferredBatchId={target.batch_id}
          preferredReason="expired"
          preferredQuantity={target.quantity}
        />
      )}
    </>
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

function NegativeTable({
  items,
  canSeeCosts,
}: {
  items: NegativeStockList['items']
  /** Only these roles may open a purchase, which carries its costs. */
  canSeeCosts: boolean
}) {
  const today = todayInColombia()
  const severalLocations = new Set(items.map((i) => i.location_id)).size > 1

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
          const purchased = last
            ? `${formatShortDate(last.purchased_on)} · ${last.supplier_name}`
            : null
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
                {!last ? (
                  <span className="text-muted-foreground">
                    Sin compras registradas
                  </span>
                ) : canSeeCosts ? (
                  <Link
                    to={`/compras?compra=${last.purchase_id}`}
                    className="underline-offset-4 hover:underline"
                  >
                    {purchased}
                  </Link>
                ) : (
                  purchased
                )}
              </td>
              <td className={actionsClass}>
                {item.is_active && (
                  <ActionLink
                    primary
                    to={`/compras/nueva?producto=${item.product_id}`}
                  >
                    Registrar compra
                  </ActionLink>
                )}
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
