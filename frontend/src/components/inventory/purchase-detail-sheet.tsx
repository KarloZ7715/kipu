import { useGetIdentity } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { CostAdjustmentForm } from '@/components/inventory/cost-adjustment-form'
import { PaperNote } from '@/components/inventory/form-parts'
import {
  PurchaseReversalView,
} from '@/components/inventory/purchase-reversal-view'
import { PurchaseSheetHeader } from '@/components/inventory/purchase-sheet-header'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { dateInColombia, formatLongDate, formatShortDate } from '@/lib/dates'
import {
  formatQuantityParts,
  formatUnitCostParts,
  isMultiUnitFactor,
  reversalKey,
} from '@/lib/kardex'
import {
  type BaseUnit,
  formatCop,
  getBaseUnitShortLabel,
} from '@/lib/money'
import { taxTag } from '@/lib/purchase-draft'
import { cn } from '@/lib/utils'
import type { Principal } from '@/providers/auth-provider'
import {
  getPurchaseDetail,
  type PurchaseDetail,
  type ReversalBalance,
} from '@/providers/inventory-provider'

type PurchaseDetailSheetProps = {
  purchaseId: string | null
  /** The kardex movement the sheet was opened from, to mark its line. */
  movementId?: string | null
  currentProductId?: string | null
  /** Defaults to owners and admins, the only roles the API allows. */
  canReverse?: boolean
  onClose: () => void
}

export function PurchaseDetailSheet(props: PurchaseDetailSheetProps) {
  const { purchaseId, onClose } = props

  return (
    <Sheet
      open={purchaseId !== null}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) onClose()
      }}
    >
      <SheetContent
        side="right"
        className="gap-0 overflow-hidden overscroll-contain p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[520px]"
      >
        {/* Remounted per purchase, so it always opens on the detail. */}
        <PurchaseViews key={purchaseId} {...props} />
      </SheetContent>
    </Sheet>
  )
}

type View =
  | { name: 'detail'; alreadyReversed?: boolean }
  | { name: 'reversal' }
  | { name: 'adjust-cost'; balance: ReversalBalance }

function PurchaseViews({
  purchaseId,
  movementId,
  currentProductId,
  canReverse,
}: PurchaseDetailSheetProps) {
  const { data: user } = useGetIdentity<Principal>()
  const mayReverse =
    canReverse ?? (user?.role === 'owner' || user?.role === 'admin')
  const [view, setView] = useState<View>({ name: 'detail' })
  const [switched, setSwitched] = useState(false)
  const [correctedCosts, setCorrectedCosts] = useState<Record<string, string>>(
    {},
  )

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['purchase-detail', purchaseId],
    queryFn: () => getPurchaseDetail(purchaseId!),
    enabled: purchaseId !== null,
    placeholderData: undefined,
    retry: false,
  })

  const show = (next: View) => {
    setSwitched(true)
    setView(next)
  }

  const incCents =
    data?.items.reduce(
      (sum, i) => (i.tax_type === 'inc' ? sum + i.tax_amount_cents : sum),
      0,
    ) ?? 0

  // A reversal row's movement is not a purchase line.
  const hasMovementLine = data?.items.some((i) => i.movement_id === movementId)

  const header = (
    <PurchaseSheetHeader
      focusTitle={switched}
      title={
        isLoading ? (
          <Skeleton className="h-6 w-44" />
        ) : data ? (
          data.supplier_invoice_number ? (
            <span>
              Factura{' '}
              <span className="font-mono text-[17px] font-medium">
                {data.supplier_invoice_number}
              </span>
            </span>
          ) : (
            <span>Compra sin factura</span>
          )
        ) : (
          'Detalle de compra'
        )
      }
      description={
        isLoading
          ? 'Cargando detalle de compra…'
          : (data?.supplier_name ?? 'Detalle de compra de solo lectura')
      }
    />
  )

  return (
    <div
      key={view.name}
      className={cn(
        'flex min-h-0 flex-1 flex-col',
        switched &&
          'motion-safe:animate-in motion-safe:fade-in-0 motion-safe:duration-[160ms]',
      )}
    >
      {view.name === 'reversal' && data ? (
        <PurchaseReversalView
          purchase={data}
          correctedCosts={correctedCosts}
          onBack={() => show({ name: 'detail' })}
          onAdjust={(balance) => show({ name: 'adjust-cost', balance })}
          onReversed={() => show({ name: 'detail' })}
          onAlreadyReversed={() =>
            show({ name: 'detail', alreadyReversed: true })
          }
        />
      ) : view.name === 'adjust-cost' ? (
        <>
          <PurchaseSheetHeader
            focusTitle
            back={{
              label: 'Volver',
              onClick: () => show({ name: 'reversal' }),
            }}
            title="Corregir costo promedio"
            description={`${view.balance.product_name}. Las ventas ya registradas no cambian.`}
          />
          <CostAdjustmentForm
            productId={view.balance.product_id}
            preferredLocationId={view.balance.location_id}
            preferredBatchId={view.balance.batch_id}
            doneLabel="Volver"
            footerClassName="bg-card"
            onCancel={() => show({ name: 'reversal' })}
            onSaved={(cost) => {
              setCorrectedCosts((prev) => ({
                ...prev,
                [reversalKey(view.balance)]: cost,
              }))
              show({ name: 'reversal' })
            }}
          />
        </>
      ) : (
        <>
          {header}

          <div className="min-h-0 flex-1 overflow-y-auto px-5 py-5">
          {isLoading && (
            <div className="flex flex-col gap-4">
              <div className="grid grid-cols-3 gap-3">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
              </div>
              <Skeleton className="h-14 w-full" />
              <Skeleton className="h-14 w-full" />
              <Skeleton className="h-14 w-full" />
            </div>
          )}

          {isError && !isLoading && (
            <div
              role="alert"
              className="flex flex-col items-center gap-3 rounded-lg border border-border bg-sidebar px-4 py-8 text-center"
            >
              <p className="text-sm font-semibold text-foreground">
                No pudimos cargar el detalle de la compra
              </p>
              <p className="text-xs text-muted-foreground">
                Revisa tu conexión e intenta otra vez.
              </p>
              <Button variant="outline" size="sm" onClick={() => refetch()}>
                Reintentar
              </Button>
            </div>
          )}

          {data && !isLoading && (
            <div className="flex flex-col gap-4">
              <dl className="flex flex-wrap gap-x-7 gap-y-2.5">
                <div>
                  <dt className="text-xs text-muted-foreground">
                    Fecha de compra
                  </dt>
                  <dd className="text-sm font-semibold tabular-nums text-foreground">
                    {formatLongDate(data.purchased_on)}
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">Recibida en</dt>
                  <dd className="text-sm font-semibold text-foreground">
                    {data.location_name}
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">Registró</dt>
                  <dd className="text-sm font-semibold text-foreground">
                    {data.created_by_name}
                  </dd>
                </div>
              </dl>

              {view.name === 'detail' && view.alreadyReversed && (
                <PaperNote>Esta compra ya estaba reversada.</PaperNote>
              )}

              {data.reversal && (
                <div className="rounded-lg border border-border bg-background px-4 py-3">
                  <p className="flex items-center gap-2 text-[13px] font-semibold text-foreground tabular-nums">
                    <span>
                      Reversada el{' '}
                      {formatLongDate(dateInColombia(data.reversal.created_at))}{' '}
                      por {data.reversal.created_by_name}
                    </span>
                    <HelpNotePopover title="¿Qué pasó aquí?" size="tall">
                      Esta mercancía ya no cuenta en tu inventario. Puedes volver
                      a registrar la misma factura.
                    </HelpNotePopover>
                  </p>
                  <p className="font-hand text-[19px] leading-6 font-bold break-words text-anil">
                    {data.reversal.reason}
                  </p>
                </div>
              )}

              <PurchaseItems
                items={data.items}
                isHere={(item) =>
                  hasMovementLine
                    ? item.movement_id === movementId
                    : item.product_id === currentProductId
                }
              />

              <dl className="flex flex-col gap-1 border-t border-border pt-3.5 text-sm tabular-nums">
                {[
                  ['Subtotal', data.subtotal_cents] as const,
                  ['IVA', data.tax_total_cents - incCents] as const,
                  ...(incCents > 0
                    ? [['Impoconsumo', incCents] as const]
                    : []),
                ].map(([label, cents]) => (
                  <div key={label} className="flex justify-between">
                    <dt className="text-muted-foreground">{label}</dt>
                    <dd className="font-medium">{formatCop(cents)}</dd>
                  </div>
                ))}
                <div className="mt-1 flex items-baseline justify-between">
                  <dt className="font-bold text-foreground">
                    Total de la compra
                  </dt>
                  <dd className="text-xl font-extrabold tracking-tight text-foreground">
                    {formatCop(data.total_cents)}
                  </dd>
                </div>
              </dl>
            </div>
          )}
          </div>

          {data?.status === 'received' && mayReverse && (
            <div className="flex shrink-0 justify-end border-t border-border bg-card px-5 py-4">
              <Button
                variant="outline"
                size="lg"
                onClick={() => show({ name: 'reversal' })}
              >
                Reversar compra
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  )
}

type Item = PurchaseDetail['items'][number]

/** The wording and figures of a line, shared by the cards and the table. */
function describeItem(item: Item) {
  const unitShort = getBaseUnitShortLabel(item.base_unit as BaseUnit)
  const multiUnit = isMultiUnitFactor(item.conversion_factor)
  return {
    quantity: formatQuantityParts(item.quantity).text,
    baseQuantity: multiUnit
      ? `son ${formatQuantityParts(item.base_quantity).text}\u00a0${unitShort}`
      : null,
    baseUnitCost: multiUnit ? formatUnitCostParts(item.base_unit_cost) : null,
    unitShort,
    lot: item.lot_code && (
      <>
        Lote <span className="font-mono">{item.lot_code}</span>
        {item.expires_on && `, vence ${formatShortDate(item.expires_on)}`}
      </>
    ),
    tax: taxTag(item.tax_type, item.tax_rate),
  }
}

/** Stacked cards on a phone, a four-column table from sm up. */
function PurchaseItems({
  items,
  isHere,
}: {
  items: Item[]
  isHere: (item: Item) => boolean
}) {
  return (
    <>
      <ul className="flex flex-col gap-2.5 sm:hidden">
        {items.map((item) => {
          const line = describeItem(item)
          const here = isHere(item)
          return (
            <li
              key={item.id}
              className={cn(
                'rounded-lg border border-border p-3 text-sm tabular-nums',
                here ? 'bg-paper-note' : 'bg-card',
              )}
            >
              {here && <span className="kx-here">Este producto</span>}
              <p className="font-semibold break-words text-foreground">
                {item.product_name}
              </p>
              <p className="text-xs break-words text-muted-foreground">
                {item.presentation_name}
              </p>
              {line.lot && (
                <p className="text-xs break-words text-muted-foreground">
                  {line.lot}
                </p>
              )}
              <Badge variant="outline" className="mt-1">
                {line.tax}
              </Badge>
              <div className="mt-2 flex flex-wrap items-end justify-between gap-x-3 gap-y-1 border-t border-border/60 pt-2">
                <div className="min-w-0">
                  <p>
                    {line.quantity} × {formatCop(item.unit_cost_cents)}
                  </p>
                  {line.baseQuantity && line.baseUnitCost && (
                    <p className="text-xs text-muted-foreground">
                      {line.baseQuantity} a {line.baseUnitCost.whole}
                      {line.baseUnitCost.cents} por&nbsp;{line.unitShort}
                    </p>
                  )}
                </div>
                <p className="ml-auto font-bold text-foreground">
                  <span className="sr-only">Total </span>
                  {formatCop(item.line_total_cents)}
                </p>
              </div>
            </li>
          )
        })}
      </ul>

      <div className="-mx-3 hidden overflow-x-auto sm:block">
        <table className="kx-purchase-lines w-full border-separate border-spacing-0 text-sm">
          <thead>
            <tr>
              <th scope="col">Producto</th>
              <th scope="col" className="kx-r">
                Cantidad
              </th>
              <th scope="col" className="kx-r">
                Costo
              </th>
              <th scope="col" className="kx-r">
                Total
              </th>
            </tr>
          </thead>
          <tbody>
            {items.map((item) => {
              const line = describeItem(item)
              const here = isHere(item)
              return (
                <tr key={item.id} data-here={here ? '' : undefined}>
                  <td>
                    {here && <span className="kx-here">Este producto</span>}
                    <span className="font-semibold text-foreground">
                      {item.product_name}
                    </span>
                    <small>{item.presentation_name}</small>
                    {line.lot && <small>{line.lot}</small>}
                    <small>{line.tax}</small>
                  </td>
                  <td className="kx-r">
                    {line.quantity}
                    {line.baseQuantity && <small>{line.baseQuantity}</small>}
                  </td>
                  <td className="kx-r">
                    {formatCop(item.unit_cost_cents)}
                    {line.baseUnitCost && (
                      <small>
                        {line.baseUnitCost.whole}
                        <span className="text-muted-foreground">
                          {line.baseUnitCost.cents}
                        </span>{' '}
                        por&nbsp;{line.unitShort}
                      </small>
                    )}
                  </td>
                  <td className="kx-r font-semibold text-foreground">
                    {formatCop(item.line_total_cents)}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </>
  )
}
