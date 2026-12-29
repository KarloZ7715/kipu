import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
import { PurchaseSheetHeader } from '@/components/inventory/purchase-sheet-header'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import {
  formatCostPair,
  formatQuantityParts,
  milliToQtyString,
  parseQtyToMilli,
  reversalKey,
} from '@/lib/kardex'
import { getBaseUnitShortLabel } from '@/lib/money'
import type { CatalogHttpError } from '@/providers/data-provider'
import {
  getPurchaseDetail,
  getPurchaseReversalPreview,
  reversePurchase,
  type PurchaseDetail,
  type ReversalBalance,
  type ReversalBlocker,
  type ReversalPreview,
} from '@/providers/inventory-provider'

const footerClass =
  'flex shrink-0 flex-col-reverse gap-2 border-t border-border bg-card px-5 py-4 sm:flex-row sm:justify-end'

const qtyText = (raw: string) => formatQuantityParts(raw).text

export function PurchaseReversalView({
  purchase,
  correctedCosts,
  onBack,
  onAdjust,
  onReversed,
  onAlreadyReversed,
}: {
  purchase: PurchaseDetail
  /** Costs corrected from this view, by reversalKey. */
  correctedCosts: Record<string, string>
  onBack: () => void
  onAdjust: (balance: ReversalBalance) => void
  onReversed: () => void
  onAlreadyReversed: () => void
}) {
  const queryClient = useQueryClient()
  const refreshStock = useRefreshStock()
  const { showSuccess } = useKipuToast()
  const [reason, setReason] = useState('')
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [resolvedConflict, setResolvedConflict] = useState<unknown>(null)
  const mountedRef = useRef(true)
  const onAlreadyReversedRef = useRef(onAlreadyReversed)

  useEffect(() => {
    onAlreadyReversedRef.current = onAlreadyReversed
  }, [onAlreadyReversed])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const {
    data: plan,
    isError,
    error: previewError,
    refetch,
  } = useQuery({
    queryKey: ['purchase-reversal-preview', purchase.id],
    queryFn: () => getPurchaseReversalPreview(purchase.id),
    retry: false,
  })

  // If the purchase was reversed elsewhere before opening this view, sync the detail.
  const previewConflict =
    isError && (previewError as Partial<CatalogHttpError>)?.statusCode === 409
  const checkingAlreadyReversed =
    previewConflict && resolvedConflict !== previewError

  useEffect(() => {
    if (!previewConflict) return
    let active = true
    void getPurchaseDetail(purchase.id)
      .then((fresh) => {
        if (!active || !mountedRef.current) return
        if (fresh.status === 'reversed') {
          queryClient.setQueryData(['purchase-detail', purchase.id], fresh)
          refreshStock()
          onAlreadyReversedRef.current()
        }
      })
      .catch(() => {})
      .finally(() => {
        if (active && mountedRef.current) setResolvedConflict(previewError)
      })
    return () => {
      active = false
    }
  }, [previewConflict, previewError, purchase.id, queryClient, refreshStock])

  const blocked = plan?.can_reverse === false
  const invoice = purchase.supplier_invoice_number

  const recover = async (err: unknown) => {
    const { statusCode, problemErrors } = err as Partial<CatalogHttpError>
    if (statusCode === 409 && problemErrors?.length) {
      const { data: fresh } = await refetch()
      if (!mountedRef.current) return
      setNotice(
        fresh?.can_reverse
          ? 'El inventario cambió. Revisa los valores antes de confirmar.'
          : 'El inventario cambió mientras revisabas.',
      )
      return
    }
    if (statusCode === 409) {
      const fresh = await getPurchaseDetail(purchase.id).catch(() => null)
      if (!mountedRef.current) return
      if (fresh?.status === 'reversed') {
        queryClient.setQueryData(['purchase-detail', purchase.id], fresh)
        refreshStock()
        onAlreadyReversed()
        return
      }
    }
    if (!mountedRef.current) return
    setNotice(
      !statusCode || statusCode >= 500
        ? 'No pudimos confirmar si se reversó. Intenta de nuevo: la compra no se reversará dos veces.'
        : 'No pudimos reversar la compra. Intenta de nuevo.',
    )
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pending || !reason.trim()) return
    setPending(true)
    setNotice(null)
    try {
      const reversed = await reversePurchase(purchase.id, reason.trim())
      queryClient.setQueryData(['purchase-detail', purchase.id], reversed)
      refreshStock()
      showSuccess('Compra reversada')
      if (mountedRef.current) onReversed()
    } catch (err) {
      await recover(err)
    } finally {
      if (mountedRef.current) setPending(false)
    }
  }

  return (
    <form noValidate onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
      <PurchaseSheetHeader
        focusTitle
        focusKey={blocked ? 'blocked' : 'reversible'}
        back={{ label: 'Volver a la compra', onClick: onBack }}
        title={
          blocked ? 'Esta compra no se puede reversar' : 'Reversar compra'
        }
        description={
          <>
            {invoice ? (
              <>
                Factura <span className="font-mono">{invoice}</span>
              </>
            ) : (
              'Compra sin factura'
            )}{' '}
            de {purchase.supplier_name}, en {purchase.location_name}
          </>
        }
      />

      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-5">
        {notice && <PaperNote>{notice}</PaperNote>}

        {!plan ? (
          isError && !checkingAlreadyReversed ? (
            <div role="alert" className="flex flex-col items-start gap-3">
              <p className="text-sm text-foreground">
                No pudimos revisar si esta compra se puede reversar.
              </p>
              <Button variant="outline" onClick={() => refetch()}>
                Reintentar
              </Button>
            </div>
          ) : (
            <div className="flex flex-col gap-3" aria-busy="true">
              <span className="sr-only" role="status">
                Revisando la compra
              </span>
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-16 w-full" />
            </div>
          )
        ) : blocked ? (
          <Blockers
            plan={plan}
            correctedCosts={correctedCosts}
            onAdjust={onAdjust}
          />
        ) : (
          <>
            <BeforeAfterTable balances={plan.balances} />
            <p className="text-[13px] leading-[18px] text-pretty text-muted-foreground">
              Las ventas ya registradas conservan su costo.
              {invoice && (
                <>
                  {' '}
                  El número <span className="font-mono">{invoice}</span> quedará
                  libre para volver a registrar la factura.
                </>
              )}{' '}
              La reversa no se puede deshacer.
            </p>
            <ReasonField
              value={reason}
              onChange={setReason}
              placeholder="Ej. La factura se registró dos veces"
            />
          </>
        )}
      </div>

      <div className={footerClass}>
        {blocked ? (
          <Button variant="outline" size="lg" onClick={onBack}>
            Volver a la compra
          </Button>
        ) : (
          <>
            <Button
              variant="outline"
              size="lg"
              disabled={pending}
              onClick={onBack}
            >
              Cancelar
            </Button>
            <Button
              type="submit"
              size="lg"
              disabled={!plan || pending || !reason.trim()}
            >
              {pending ? 'Reversando…' : 'Reversar compra'}
            </Button>
          </>
        )}
      </div>
    </form>
  )
}

function LotCode({ code }: { code: string }) {
  return (
    <span className="rounded border border-border bg-card px-1.5 py-0.5 font-mono text-xs font-medium">
      {code}
    </span>
  )
}

function BeforeAfterTable({ balances }: { balances: ReversalBalance[] }) {
  return (
    <>
      <ul className="flex flex-col gap-2.5 sm:hidden">
        {balances.map((b) => {
          const unit = getBaseUnitShortLabel(b.base_unit)
          const cost = formatCostPair(
            b.avg_cost_before,
            b.avg_cost_after ?? b.avg_cost_before,
          )
          return (
            <li
              key={reversalKey(b)}
              className="rounded-lg border border-border bg-card p-3 text-sm tabular-nums"
            >
              <div className="mb-2 flex flex-wrap items-center gap-2">
                <span className="font-bold break-words">{b.product_name}</span>
                {b.lot_code && <LotCode code={b.lot_code} />}
              </div>
              <dl className="grid grid-cols-2 gap-2 text-xs">
                <div className="rounded bg-background/60 px-2.5 py-1.5">
                  <dt className="text-muted-foreground">Stock</dt>
                  <dd className="mt-0.5 flex flex-wrap items-baseline gap-1 text-sm">
                    <span className="text-muted-foreground">
                      {qtyText(b.quantity_before)} {unit}
                    </span>
                    <span aria-hidden="true" className="text-muted-foreground">
                      →
                    </span>
                    <span className="font-bold text-foreground">
                      {qtyText(b.quantity_after)} {unit}
                    </span>
                  </dd>
                </div>
                <div className="rounded bg-background/60 px-2.5 py-1.5">
                  <dt className="text-muted-foreground">Costo promedio</dt>
                  <dd className="mt-0.5 flex flex-wrap items-baseline gap-1 text-sm">
                    <span className="text-muted-foreground">{cost.before}</span>
                    <span aria-hidden="true" className="text-muted-foreground">
                      →
                    </span>
                    <span className="font-bold text-foreground">
                      {cost.after}
                    </span>
                  </dd>
                </div>
              </dl>
            </li>
          )
        })}
      </ul>

      <table className="hidden w-full border-collapse text-sm tabular-nums sm:table">
        <thead className="text-[13px]">
          <tr>
            <th scope="colgroup" colSpan={2} className="pb-1 font-bold">
              Stock
            </th>
            <th aria-hidden="true" className="w-3" />
            <th scope="colgroup" colSpan={2} className="pb-1 font-bold">
              Costo promedio
            </th>
          </tr>
          <tr className="border-b border-border text-xs text-muted-foreground">
            <th scope="col" className="px-2 py-1 text-right font-normal">
              Hoy
            </th>
            <th
              scope="col"
              className="bg-background px-2 py-1 text-right font-semibold text-foreground"
            >
              Queda
            </th>
            <th aria-hidden="true" />
            <th scope="col" className="px-2 py-1 text-right font-normal">
              Hoy
            </th>
            <th
              scope="col"
              className="bg-background px-2 py-1 text-right font-semibold text-foreground"
            >
              Queda
            </th>
          </tr>
        </thead>
        {balances.map((b) => {
          const unit = getBaseUnitShortLabel(b.base_unit)
          const cost = formatCostPair(
            b.avg_cost_before,
            b.avg_cost_after ?? b.avg_cost_before,
          )
          return (
            <tbody key={reversalKey(b)} className="border-b border-border">
              <tr>
                <th scope="rowgroup" colSpan={5} className="pt-2.5 text-left">
                  <span className="mr-2 font-bold break-words">
                    {b.product_name}
                  </span>
                  {b.lot_code && <LotCode code={b.lot_code} />}
                </th>
              </tr>
              <tr className="whitespace-nowrap">
                <td className="px-2 py-1.5 text-right text-muted-foreground">
                  {qtyText(b.quantity_before)} {unit}
                </td>
                <td className="bg-background px-2 py-1.5 text-right font-bold">
                  {qtyText(b.quantity_after)} {unit}
                </td>
                <td />
                <td className="px-2 py-1.5 text-right text-muted-foreground">
                  {cost.before}
                </td>
                <td className="bg-background px-2 py-1.5 text-right font-bold">
                  {cost.after}
                </td>
              </tr>
            </tbody>
          )
        })}
      </table>
    </>
  )
}

function blockerText(blocker: ReversalBlocker, balance?: ReversalBalance) {
  switch (blocker.code) {
    case 'insufficient_quantity': {
      if (!balance) return 'No alcanza para devolver la compra completa.'
      const unit = getBaseUnitShortLabel(balance.base_unit)
      // quantity_after may be negative here, so only the difference is shown.
      const received = milliToQtyString(
        parseQtyToMilli(balance.quantity_before) -
          parseQtyToMilli(balance.quantity_after),
      )
      return `Entraron ${qtyText(received)} ${unit} y hoy hay ${qtyText(balance.quantity_before)}. No alcanza para devolver la compra completa.`
    }
    case 'negative_value':
      return 'El stock de hoy vale menos de lo que habría que descontar por esta compra.'
    case 'value_without_stock':
      return 'El stock quedaría en 0, pero todavía con un valor en pesos.'
    case 'stock_depleted_since':
      return 'El stock estuvo en cero o en negativo antes o después de esta compra. Ya no se puede separar cuánto aportó al costo promedio.'
    case 'cost_corrected_since':
      return 'El costo promedio se corrigió después de esta compra, y esa corrección reemplazó su costo.'
    case 'batch_expired':
      return `El lote ${balance?.lot_code ?? ''} está vencido. Solo puede salir con una baja autorizada por un supervisor.`
    case 'cost_out_of_range':
      return 'Sin esta compra, el costo promedio quedaría demasiado alto para registrarlo.'
  }
}

function Blockers({
  plan,
  correctedCosts,
  onAdjust,
}: {
  plan: ReversalPreview
  correctedCosts: Record<string, string>
  onAdjust: (balance: ReversalBalance) => void
}) {
  const groups = new Map<string, ReversalBlocker[]>()
  for (const blocker of plan.blockers) {
    const key = reversalKey(blocker)
    groups.set(key, [...(groups.get(key) ?? []), blocker])
  }

  return (
    <>
      <p className="text-sm text-foreground">
        Una compra se reversa completa. Esto lo impide:
      </p>
      <ul className="flex flex-col gap-2.5">
        {[...groups].map(([key, blockers]) => {
          const balance = plan.balances.find((b) => reversalKey(b) === key)
          const canCorrect = blockers.some(
            (b) => b.remedy === 'cost_adjustment',
          )
          return (
            <li
              key={key}
              className="rounded-lg border border-border bg-background px-4 py-3 text-sm tabular-nums"
            >
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="font-bold break-words">
                  {balance?.product_name}
                </h3>
                {balance?.lot_code && <LotCode code={balance.lot_code} />}
                {blockers.some((b) => b.code === 'batch_expired') && (
                  <span className="rounded border border-[#E2CF97] bg-paper-note px-1.5 py-0.5 text-xs font-semibold text-maiz-ink dark:border-border">
                    Vencido
                  </span>
                )}
              </div>
              {blockers.map((b) => (
                <p key={b.code} className="mt-1 text-pretty">
                  {blockerText(b, balance)}
                </p>
              ))}
              {canCorrect && balance && (
                <div className="mt-2.5 border-t border-border pt-2.5">
                  {correctedCosts[key] ? (
                    <p role="status" className="text-[13px] font-semibold">
                      Costo corregido a {correctedCosts[key]}
                    </p>
                  ) : (
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <p className="max-w-[30ch] text-[13px] leading-[18px] text-muted-foreground">
                        Si el costo quedó mal, puedes corregirlo. Las cantidades
                        no cambian.
                      </p>
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-10"
                        onClick={() => onAdjust(balance)}
                      >
                        Corregir costo
                      </Button>
                    </div>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ul>
    </>
  )
}
