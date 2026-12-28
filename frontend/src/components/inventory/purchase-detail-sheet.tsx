import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { dateInColombia, formatLongDate } from '@/lib/dates'
import {
  formatQuantityParts,
  formatUnitCostParts,
  isMultiUnitFactor,
} from '@/lib/kardex'
import {
  type BaseUnit,
  formatCop,
  getBaseUnitShortLabel,
} from '@/lib/money'
import { getPurchaseDetail } from '@/providers/inventory-provider'

type PurchaseDetailSheetProps = {
  purchaseId: string | null
  movementId: string | null
  currentProductId: string
  onClose: () => void
}

export function PurchaseDetailSheet({
  purchaseId,
  movementId,
  currentProductId,
  onClose,
}: PurchaseDetailSheetProps) {
  const open = purchaseId !== null

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['purchase-detail', purchaseId],
    queryFn: () => getPurchaseDetail(purchaseId!),
    enabled: open,
    placeholderData: undefined,
    retry: false,
  })

  // A reversal row's movement is not a purchase line.
  const hasMovementLine = data?.items.some((i) => i.movement_id === movementId)

  return (
    <Sheet
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) onClose()
      }}
    >
      <SheetContent
        side="right"
        className="overflow-y-auto p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[520px]"
      >
        <SheetHeader className="border-b border-border bg-card px-5 py-4 pr-12">
          <SheetTitle className="text-[19px] leading-6 font-extrabold tracking-tight">
            {isLoading ? (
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
            )}
          </SheetTitle>
          <SheetDescription>
            {isLoading
              ? 'Cargando detalle de compra...'
              : (data?.supplier_name ?? 'Detalle de compra de solo lectura')}
          </SheetDescription>
        </SheetHeader>

        <div className="px-5 py-5">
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
                {data.reversal && (
                  <>
                    <div>
                      <dt className="text-xs text-muted-foreground">Estado</dt>
                      <dd className="text-sm font-semibold text-foreground">
                        Reversada
                      </dd>
                    </div>
                    <div>
                      <dt className="text-xs text-muted-foreground">
                        Fecha de reversa
                      </dt>
                      <dd className="text-sm font-semibold tabular-nums text-foreground">
                        {formatLongDate(
                          dateInColombia(data.reversal.created_at),
                        )}
                      </dd>
                    </div>
                    <div>
                      <dt className="text-xs text-muted-foreground">Reversó</dt>
                      <dd className="text-sm font-semibold text-foreground">
                        {data.reversal.created_by_name}
                      </dd>
                    </div>
                    <div className="w-full">
                      <dt className="text-xs text-muted-foreground">
                        Motivo de la reversa
                      </dt>
                      <dd className="text-sm font-semibold break-words text-foreground">
                        {data.reversal.reason}
                      </dd>
                    </div>
                  </>
                )}
              </dl>

              <div className="-mx-3 overflow-x-auto">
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
                    {data.items.map((item) => {
                      const isHere = hasMovementLine
                        ? item.movement_id === movementId
                        : item.product_id === currentProductId
                      const presQty = formatQuantityParts(item.quantity).text
                      const baseQty = formatQuantityParts(
                        item.base_quantity,
                      ).text
                      const unitShort = getBaseUnitShortLabel(
                        item.base_unit as BaseUnit,
                      )
                      const multiUnit = isMultiUnitFactor(
                        item.conversion_factor,
                      )
                      const baseUnitCost = multiUnit
                        ? formatUnitCostParts(item.base_unit_cost)
                        : null

                      return (
                        <tr key={item.id} data-here={isHere ? '' : undefined}>
                          <td>
                            {isHere && (
                              <span className="kx-here">Este producto</span>
                            )}
                            <span className="font-semibold text-foreground">
                              {item.product_name}
                            </span>
                            <small>{item.presentation_name}</small>
                          </td>
                          <td className="kx-r">
                            {presQty}
                            {multiUnit && (
                              <small>
                                son {baseQty}&nbsp;{unitShort}
                              </small>
                            )}
                          </td>
                          <td className="kx-r">
                            {formatCop(item.unit_cost_cents)}
                            {baseUnitCost && (
                              <small>
                                {baseUnitCost.whole}
                                <span className="text-muted-foreground">
                                  {baseUnitCost.cents}
                                </span>{' '}
                                por&nbsp;{unitShort}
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

              <div className="flex items-baseline justify-between border-t border-border pt-3.5">
                <span className="text-sm font-bold text-foreground">
                  Total de la compra
                </span>
                <span className="text-xl font-extrabold tracking-tight tabular-nums text-foreground">
                  {formatCop(data.total_cents)}
                </span>
              </div>
            </div>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
