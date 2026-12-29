import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangleIcon,
  ArrowLeftIcon,
  ChevronRightIcon,
  LockIcon,
  PlusIcon,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { AdjustStockDialog } from '@/components/inventory/adjust-stock-dialog'
import { LotStatusBadge, MedicineBadge } from '@/components/inventory/lot-badges'
import { LoadError } from '@/components/state-blocks'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import {
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { formatShortDate, todayInColombia } from '@/lib/dates'
import {
  formatCostMicros,
  parseApiDecimalToMicros,
  parseQtyToMilli,
} from '@/lib/kardex'
import {
  batchDaysLeft,
  expiryDayCopy,
  lotStatus,
  lotTrackingRefusal,
  SOON_DAYS,
  splitLots,
} from '@/lib/lots'
import { getBaseUnitShortLabel } from '@/lib/money'
import { formatMilli } from '@/lib/stock'
import { isUnconfirmed } from '@/lib/write-errors'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  getProductBatches,
  type ProductBatch,
  type ProductBatches,
  setLotTracking,
} from '@/providers/inventory-provider'
import { fieldProblems, getProduct } from '@/providers/purchasing-provider'

type Props = {
  productId: string
  /** Shows "Volver" when the view sits on top of another one. */
  onBack?: () => void
  /** A link is leaving for another page. */
  onNavigate: () => void
  onTurnedOff: () => void
}

/** A product's stock by lot, for the catalog drawer and the alerts panel. */
export function ProductLotsView(props: Props) {
  const stock = useQuery({
    queryKey: ['product-batches', props.productId],
    queryFn: () => getProductBatches(props.productId),
    retry: false,
  })
  const product = useQuery({
    queryKey: ['purchase-product', props.productId],
    queryFn: () => getProduct(props.productId),
    retry: false,
  })
  const { mutate: checkError } = useOnError()
  const error = stock.error ?? product.error

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const data = stock.data
  return (
    <div className="flex h-full min-h-0 flex-col">
      <SheetHeader className="border-b border-border bg-card px-4 py-3 pr-12 sm:px-5">
        {props.onBack && (
          <button
            type="button"
            onClick={props.onBack}
            className="inline-flex min-h-8 items-center gap-1 self-start text-sm font-semibold text-monte hover:underline"
          >
            <ArrowLeftIcon className="size-4" aria-hidden="true" />
            Volver
          </button>
        )}
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <SheetTitle className="min-w-0 text-lg font-bold break-words">
            {data?.product_name ?? 'Lotes del producto'}
          </SheetTitle>
          {data?.is_medicine && <MedicineBadge />}
        </div>
        <SheetDescription className="sr-only">
          Existencias por lote y vencimiento
        </SheetDescription>
      </SheetHeader>
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-4 sm:px-5">
        {data && product.data ? (
          <Lots {...props} stock={data} isActive={product.data.is_active} />
        ) : error ? (
          <LoadError
            title="No pudimos cargar los lotes"
            onRetry={() => {
              void stock.refetch()
              void product.refetch()
            }}
          />
        ) : (
          <div aria-busy="true" className="flex flex-col gap-3">
            <span className="sr-only" role="status">
              Cargando lotes
            </span>
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-24 w-full" />
            <Skeleton className="h-24 w-full" />
          </div>
        )}
      </div>
    </div>
  )
}

function Lots({
  productId,
  onNavigate,
  onTurnedOff,
  stock,
  isActive,
}: Props & { stock: ProductBatches; isActive: boolean }) {
  const { data: user } = useGetIdentity<Principal>()
  const canManage = user?.role === 'owner' || user?.role === 'admin'
  const today = todayInColombia()
  const unit = getBaseUnitShortLabel(stock.base_unit)
  const { stocked, depleted, lotCount, totalMilli } = splitLots(stock.batches)
  const severalLocations =
    new Set(stock.batches.map((b) => b.location_id)).size > 1
  const sellable = parseQtyToMilli(stock.sellable)
  const expired = parseQtyToMilli(stock.expired)
  const allExpired = sellable === 0n && expired > 0n
  const expiredLots = stocked.filter((b) => b.is_expired)
  const [target, setTarget] = useState<ProductBatch | null>(null)
  const [adjustOpen, setAdjustOpen] = useState(false)
  const [showDepleted, setShowDepleted] = useState(false)

  const dispose = (lot: ProductBatch) => {
    setTarget(lot)
    setAdjustOpen(true)
  }
  const quantity = (milli: bigint) => `${formatMilli(milli)} ${unit}`

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          Para vender{' '}
          <strong className="text-foreground tabular-nums">
            {quantity(sellable)}
          </strong>
          {' · '}Vencidas{' '}
          <strong
            className={
              expired > 0n
                ? 'text-destructive tabular-nums'
                : 'text-foreground tabular-nums'
            }
          >
            {quantity(expired)}
          </strong>
        </p>
        {isActive && (
          <Button
            variant={allExpired ? 'outline' : 'default'}
            className="h-10"
            nativeButton={false}
            onClick={onNavigate}
            render={<Link to={`/compras/nueva?producto=${productId}`} />}
          >
            <PlusIcon data-icon="inline-start" />
            Registrar compra
          </Button>
        )}
      </div>

      {allExpired && expiredLots.length > 0 && (
        <div className="flex flex-col gap-3 rounded-lg bg-destructive-tint p-3.5">
          <p className="flex items-start gap-2 text-sm font-bold text-foreground">
            <AlertTriangleIcon
              aria-hidden="true"
              className="mt-0.5 size-4 shrink-0 text-destructive"
            />
            Todo lo que queda está vencido: {quantity(expired)}. No se puede
            vender.
          </p>
          <Button className="h-11" onClick={() => dispose(expiredLots[0])}>
            Dar de baja
          </Button>
        </div>
      )}

      {stocked.length === 0 && depleted.length === 0 && (
        <p className="rounded-lg border border-dashed border-border-strong/60 px-4 py-6 text-center text-sm text-muted-foreground">
          Aún no hay lotes. Entrarán con la próxima compra.
        </p>
      )}

      <ul className="flex flex-col gap-2 empty:hidden">
        {stocked.map((lot) => {
          const days = batchDaysLeft(lot, today)
          const dayCopy = expiryDayCopy(days).toLowerCase()
          // The callout already offers the only expired lot there is.
          const offered =
            allExpired && expiredLots.length === 1 && lot.is_expired
          return (
            <li
              key={`${lot.batch_id}:${lot.location_id}`}
              className="flex items-center justify-between gap-3 rounded-lg border border-border bg-card px-3.5 py-2.5"
            >
              <div className="min-w-0">
                <p className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-sm font-bold break-all">
                    {lot.lot_code}
                  </span>
                  <LotStatusBadge status={lotStatus(lot.is_expired, days)} />
                </p>
                {lot.expires_on && (
                  <p className="text-xs text-muted-foreground">
                    {lot.is_expired ? 'Venció el' : 'Vence el'}{' '}
                    {formatShortDate(lot.expires_on)}
                    {(lot.is_expired || days <= SOON_DAYS) && ` · ${dayCopy}`}
                  </p>
                )}
                <p className="text-sm font-semibold tabular-nums">
                  {quantity(parseQtyToMilli(lot.quantity))}
                  {canManage && lot.avg_cost !== undefined && (
                    <>
                      {' · '}
                      {formatCostMicros(
                        parseApiDecimalToMicros(lot.avg_cost),
                      ).replace(/,00$/, '')}{' '}
                      / {unit}
                    </>
                  )}
                </p>
                {severalLocations && (
                  <p className="text-xs text-muted-foreground">
                    {lot.location_name}
                  </p>
                )}
              </div>
              {!offered && (
                <Button
                  variant={lot.is_expired ? 'default' : 'outline'}
                  className="h-10 shrink-0"
                  aria-label={`Dar de baja el lote ${lot.lot_code}${severalLocations ? ` en ${lot.location_name}` : ''}`}
                  onClick={() => dispose(lot)}
                >
                  Dar de baja
                </Button>
              )}
            </li>
          )
        })}
      </ul>

      {depleted.length > 0 && (
        <div>
          <button
            type="button"
            aria-expanded={showDepleted}
            onClick={() => setShowDepleted((open) => !open)}
            className="inline-flex min-h-10 items-center gap-1.5 text-sm font-semibold text-muted-foreground hover:text-foreground"
          >
            <ChevronRightIcon
              aria-hidden="true"
              className={showDepleted ? 'size-4 rotate-90' : 'size-4'}
            />
            {depleted.length === 1
              ? '1 lote agotado'
              : `${depleted.length} lotes agotados`}
          </button>
          {showDepleted && (
            <ul className="flex flex-col gap-1 pl-5.5 text-xs text-muted-foreground">
              {depleted.map((lot) => (
                <li key={lot.batch_id}>
                  <span className="font-mono">{lot.lot_code}</span>
                  {lot.expires_on &&
                    ` · ${lot.is_expired ? 'venció' : 'vence'} el ${formatShortDate(lot.expires_on)}`}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      {canManage && (
        <TurnOffLots
          productId={productId}
          isMedicine={stock.is_medicine}
          stockNote={
            totalMilli > 0n
              ? `Aún hay ${quantity(totalMilli)} en ${lotCount === 1 ? '1 lote' : `${lotCount} lotes`}. Para quitar el control, primero deben quedar en cero.`
              : null
          }
          onTurnedOff={onTurnedOff}
        />
      )}

      <AdjustStockDialog
        open={adjustOpen}
        onOpenChange={setAdjustOpen}
        productId={productId}
        preferredLocationId={target?.location_id}
        preferredBatchId={target?.batch_id ?? undefined}
        preferredReason={target?.is_expired ? 'expired' : undefined}
        preferredQuantity={target?.is_expired ? target.quantity : undefined}
      />
    </>
  )
}

function TurnOffLots({
  productId,
  isMedicine,
  stockNote,
  onTurnedOff,
}: {
  productId: string
  isMedicine: boolean
  /** Why it cannot be turned off yet, or null when it can. */
  stockNote: string | null
  onTurnedOff: () => void
}) {
  const refreshStock = useRefreshStock()
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const [confirming, setConfirming] = useState(false)
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const succeed = () => {
    refreshStock()
    showSuccess('El producto ya no se controla por lote')
    if (mounted.current) onTurnedOff()
  }

  const turnOff = async () => {
    setConfirming(false)
    setPending(true)
    setNotice(null)
    try {
      await setLotTracking(productId, {
        requires_lot: false,
        is_medicine: false,
      })
      succeed()
      return
    } catch (err) {
      if (isUnconfirmed(err)) {
        const product = await getProduct(productId).catch(() => null)
        if (product && !product.requires_lot) {
          succeed()
          return
        }
        setNotice('No pudimos confirmar el cambio. Intenta de nuevo.')
      } else {
        const status = getCatalogErrorStatus(err)
        const refusal = lotTrackingRefusal(status, fieldProblems(err))
        if (status === 401) checkError(err as Error)
        if (refusal.kind === 'stock_in_lots') {
          refreshStock()
          setNotice(
            'Aún hay existencias en lotes. Primero deben quedar en cero.',
          )
        } else if (refusal.kind === 'busy') {
          setNotice('Hay ventas en curso de este producto. Intenta de nuevo.')
        } else {
          setNotice('No pudimos quitar el control por lotes.')
        }
      }
    }
    if (mounted.current) setPending(false)
  }

  return (
    <div className="mt-1 flex flex-col gap-2">
      {stockNote ? (
        <p className="flex items-start gap-2 rounded-lg border border-border bg-background/70 px-3 py-2.5 text-xs text-muted-foreground">
          <LockIcon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
          {stockNote}
        </p>
      ) : (
        <Button
          variant="ghost"
          className="h-10 self-start text-muted-foreground"
          disabled={pending}
          onClick={() => setConfirming(true)}
        >
          Dejar de controlar por lote
        </Button>
      )}
      {notice && (
        <p role="alert" className="text-sm text-destructive">
          {notice}
        </p>
      )}
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>¿Dejar de controlar por lote?</AlertDialogTitle>
            <AlertDialogDescription>
              Las próximas compras no pedirán lote ni vencimiento.
              {isMedicine &&
                ' También dejará de estar marcado como medicamento.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancelar</AlertDialogCancel>
            <AlertDialogAction onClick={() => void turnOff()}>
              Dejar de controlar
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
