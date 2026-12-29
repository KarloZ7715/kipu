import { useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangleIcon,
  ArrowLeftIcon,
  PlusIcon,
  Trash2Icon,
} from 'lucide-react'
import { type FormEvent, useEffect, useId, useRef, useState } from 'react'
import { Link } from 'react-router'
import { PaperNote } from '@/components/inventory/form-parts'
import { LotHelp } from '@/components/purchasing/purchase-lines'
import { LoadError } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { formatShortDate, todayInColombia } from '@/lib/dates'
import { milliToQtyString } from '@/lib/kardex'
import {
  assignmentCounter,
  type LocationStock,
  type LotRow,
  type LotRowErrors,
  lotTrackingRefusal,
  remainingMilli,
  unassignedStock,
  validateLotRows,
} from '@/lib/lots'
import { formatDecimalInput, getBaseUnitShortLabel } from '@/lib/money'
import { normalizeLotCode } from '@/lib/purchase-draft'
import { formatMilli, parseQuantityInput } from '@/lib/stock'
import { cn } from '@/lib/utils'
import { isUnconfirmed } from '@/lib/write-errors'
import {
  getCatalogErrorStatus,
  type ProductDetail,
} from '@/providers/data-provider'
import {
  getProductBatches,
  setLotTracking,
} from '@/providers/inventory-provider'
import { fieldProblems, getProduct } from '@/providers/purchasing-provider'

type Props = {
  product: ProductDetail
  onBack: () => void
  /** A link is leaving for another page. */
  onNavigate: () => void
  onActivated: () => void
}

/** Turns lot tracking on, moving the stock there is today into lots. */
export function LotActivationView(props: Props) {
  const { product, onBack } = props
  const stock = useQuery({
    queryKey: ['product-batches', product.id],
    queryFn: () => getProductBatches(product.id),
    staleTime: 0,
    retry: false,
  })
  const { mutate: checkError } = useOnError()

  useEffect(() => {
    if (stock.error) checkError(stock.error)
  }, [stock.error, checkError])

  return (
    <div className="flex h-full min-h-0 flex-col">
      <SheetHeader className="border-b border-border bg-card px-4 py-3 pr-12 sm:px-5">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex min-h-8 items-center gap-1 self-start text-sm font-semibold text-monte hover:underline"
        >
          <ArrowLeftIcon className="size-4" aria-hidden="true" />
          Volver
        </button>
        <SheetTitle className="text-lg font-bold">
          Activar control por lotes
        </SheetTitle>
        <SheetDescription className="break-words">
          {product.name}
        </SheetDescription>
      </SheetHeader>
      {stock.data ? (
        <ActivationForm
          {...props}
          stock={unassignedStock(stock.data.batches)}
          onStale={() => void stock.refetch()}
        />
      ) : (
        <div className="flex flex-col gap-3 p-4 sm:p-5">
          {stock.isError ? (
            <LoadError
              title="No pudimos cargar el stock"
              onRetry={() => void stock.refetch()}
            />
          ) : (
            <>
              <Skeleton className="h-6 w-40" />
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
            </>
          )}
        </div>
      )}
    </div>
  )
}

function ActivationForm({
  product,
  onBack,
  onNavigate,
  onActivated,
  stock,
  onStale,
}: Props & { stock: LocationStock[]; onStale: () => void }) {
  const refreshStock = useRefreshStock()
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const medicineId = useId()
  const today = todayInColombia()
  const unit = getBaseUnitShortLabel(product.base_unit)
  const [isMedicine, setIsMedicine] = useState(false)
  const [typed, setTyped] = useState<Record<string, LotRow[]>>({})
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  /** The stock changed under the form; its new total is read again. */
  const [stale, setStale] = useState(false)
  const [negativeSeen, setNegativeSeen] = useState<bigint | null>(null)
  const [conflict, setConflict] = useState<{
    lotCode: string
    expiresOn: string
  } | null>(null)
  const formRef = useRef<HTMLFormElement>(null)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const negativeRead = stock.reduce(
    (sum, s) => (s.milli < 0n ? sum + s.milli : sum),
    0n,
  )
  // The refusal may arrive before the stock is read again.
  const negative = negativeRead < 0n ? negativeRead : (negativeSeen ?? 0n)
  const total = stock.reduce((sum, s) => sum + s.milli, 0n)

  if (negative < 0n) {
    return (
      <div className="flex flex-col gap-3 p-4 sm:p-5">
        <p
          role="alert"
          className="flex items-start gap-2 rounded-lg bg-destructive-tint px-3.5 py-3 text-sm font-semibold"
        >
          <AlertTriangleIcon
            aria-hidden="true"
            className="mt-0.5 size-4 shrink-0 text-destructive"
          />
          Hay {formatMilli(negative)} {unit}. Corrige el stock antes de activar
          lotes.
        </p>
        <div className="flex flex-wrap justify-end gap-2">
          {product.is_active && (
            <Button
              className="h-10"
              nativeButton={false}
              onClick={onNavigate}
              render={<Link to={`/compras/nueva?producto=${product.id}`} />}
            >
              Registrar compra
            </Button>
          )}
          <Button
            variant="outline"
            className="h-10"
            nativeButton={false}
            onClick={onNavigate}
            render={<Link to={`/inventario/conteo?producto=${product.id}`} />}
          >
            Contar
          </Button>
        </div>
      </div>
    )
  }

  const rowsOf = (location: LocationStock): LotRow[] =>
    typed[location.locationId] ?? [
      {
        key: location.locationId,
        lotCode: '',
        expiresOn: '',
        quantity: formatDecimalInput(milliToQtyString(location.milli)),
      },
    ]
  const allRows = stock.flatMap(rowsOf)
  const errors: Record<string, LotRowErrors> = submitted
    ? validateLotRows(allRows)
    : {}
  const single = stock.length === 1

  const change = (location: LocationStock, rows: LotRow[]) => {
    setTyped((current) => ({ ...current, [location.locationId]: rows }))
    setNotice(null)
    setConflict(null)
  }

  const focusProblem = () =>
    requestAnimationFrame(() =>
      formRef.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    )

  const succeed = () => {
    refreshStock()
    showSuccess('Lotes activados')
    if (mounted.current) onActivated()
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setNotice(null)
    setStale(false)
    setConflict(null)
    const complete = stock.every(
      (s) => assignmentCounter(rowsOf(s), s.milli, unit).done,
    )
    if (Object.keys(validateLotRows(allRows)).length > 0 || !complete) {
      focusProblem()
      return
    }
    setPending(true)
    try {
      await setLotTracking(product.id, {
        requires_lot: true,
        is_medicine: isMedicine,
        assignments: stock.flatMap((location) =>
          rowsOf(location).map((row) => ({
            location_id: location.locationId,
            lot_code: normalizeLotCode(row.lotCode)!,
            expires_on: row.expiresOn,
            quantity: milliToQtyString(parseQuantityInput(row.quantity)!),
          })),
        ),
      })
      succeed()
      return
    } catch (err) {
      if (isUnconfirmed(err)) {
        // Sending it again would fail if the first attempt did turn lots on.
        const fresh = await getProduct(product.id).catch(() => null)
        if (fresh?.requires_lot) {
          succeed()
          return
        }
        if (!mounted.current) return
        setNotice('No pudimos confirmar si se activó. Intenta de nuevo.')
      } else {
        if (!mounted.current) return
        const status = getCatalogErrorStatus(err)
        const refusal = lotTrackingRefusal(status, fieldProblems(err))
        if (status === 401) checkError(err as Error)
        switch (refusal.kind) {
          case 'stock_changed':
            setStale(true)
            onStale()
            break
          case 'negative':
            setNegativeSeen(refusal.totalMilli)
            onStale()
            break
          case 'lot_conflict':
            setConflict(refusal)
            focusProblem()
            break
          case 'stock_in_lots':
            setNotice(
              'Aún hay existencias en lotes. Primero deben quedar en cero.',
            )
            break
          case 'busy':
            setNotice('Hay ventas en curso de este producto. Intenta de nuevo.')
            break
          case 'forbidden':
            setNotice('Tu negocio no tiene activo el control por lotes.')
            break
          default:
            setNotice('No pudimos activar los lotes. Revisa los datos.')
        }
      }
    }
    if (mounted.current) setPending(false)
  }

  const counter = (location: LocationStock, className: string) => {
    const { done, text } = assignmentCounter(
      rowsOf(location),
      location.milli,
      unit,
    )
    return (
      <p
        aria-live="polite"
        className={cn(
          'rounded-lg px-3 py-2 text-sm font-bold tabular-nums',
          done
            ? 'bg-monte-tint text-monte'
            : 'border border-maiz-ink/30 bg-paper-note text-maiz-ink',
          className,
        )}
      >
        {text}
      </p>
    )
  }

  return (
    <form
      ref={formRef}
      noValidate
      onSubmit={submit}
      className="flex min-h-0 flex-1 flex-col"
    >
      <fieldset
        disabled={pending}
        className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-4 sm:px-5"
      >
        <label
          htmlFor={medicineId}
          className="flex cursor-pointer items-center gap-2.5 border-b border-border pb-3 text-sm"
        >
          <Switch
            id={medicineId}
            checked={isMedicine}
            onCheckedChange={setIsMedicine}
          />
          Es medicamento
        </label>

        {stale && (
          <PaperNote>
            El stock cambió mientras repartías: ahora hay {formatMilli(total)}{' '}
            {unit}.
          </PaperNote>
        )}

        {stock.length === 0 && (
          <p className="text-sm text-muted-foreground">
            No hay existencias por repartir. Desde ahora cada compra pedirá lote
            y vencimiento.
          </p>
        )}

        {stock.map((location) => {
          const rows = rowsOf(location)
          const counted = assignmentCounter(rows, location.milli, unit)
          const update = (key: string, patch: Partial<LotRow>) =>
            change(
              location,
              rows.map((r) => (r.key === key ? { ...r, ...patch } : r)),
            )
          return (
            <section key={location.locationId} className="flex flex-col gap-2.5">
              {!single && (
                <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                  {location.locationName}
                </h3>
              )}
              <h4 className="flex items-center gap-2 text-sm font-bold">
                Reparte las {formatMilli(location.milli)} {unit} que hay hoy
                <LotHelp />
              </h4>
              <div
                aria-hidden="true"
                className="grid grid-cols-[minmax(0,1fr)_10rem_5.5rem_2.5rem] gap-2 text-xs font-semibold text-muted-foreground max-sm:hidden"
              >
                <span>Lote</span>
                <span>Vence</span>
                <span>Cantidad</span>
              </div>
              {rows.map((row, index) => {
                const found = errors[row.key] ?? {}
                const code = normalizeLotCode(row.lotCode)
                const clash =
                  conflict && code === conflict.lotCode ? conflict : null
                const id = `${medicineId}-${row.key}`
                const remove = rows.length > 1 && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-lg"
                    className="size-10"
                    aria-label={`Quitar lote ${index + 1}`}
                    onClick={() =>
                      change(
                        location,
                        rows.filter((r) => r.key !== row.key),
                      )
                    }
                  >
                    <Trash2Icon />
                  </Button>
                )
                return (
                  <div
                    key={row.key}
                    className="flex flex-col gap-1 max-sm:rounded-lg max-sm:border max-sm:border-border max-sm:p-3"
                  >
                    <div className="flex min-h-8 items-center justify-between text-xs font-semibold text-muted-foreground sm:hidden">
                      Lote {index + 1}
                      {remove}
                    </div>
                    <div className="grid grid-cols-2 items-start gap-2 sm:grid-cols-[minmax(0,1fr)_10rem_5.5rem_2.5rem]">
                      <div className="col-span-2 min-w-0 sm:col-span-1">
                        <label
                          htmlFor={`${id}-lot`}
                          className="mb-1 block text-xs font-semibold sm:sr-only"
                        >
                          Lote
                        </label>
                        <Input
                          id={`${id}-lot`}
                          autoComplete="off"
                          autoCapitalize="characters"
                          spellCheck={false}
                          maxLength={64}
                          value={row.lotCode}
                          aria-invalid={Boolean(found.lotCode)}
                          onChange={(e) =>
                            update(row.key, { lotCode: e.target.value })
                          }
                          className="h-10 font-mono uppercase"
                        />
                      </div>
                      <div className="min-w-0">
                        <label
                          htmlFor={`${id}-expiry`}
                          className="mb-1 block text-xs font-semibold sm:sr-only"
                        >
                          Vence
                        </label>
                        <Input
                          id={`${id}-expiry`}
                          type="date"
                          max="2100-12-31"
                          value={row.expiresOn}
                          aria-invalid={Boolean(found.expiresOn || clash)}
                          onChange={(e) =>
                            update(row.key, { expiresOn: e.target.value })
                          }
                          className="h-10 tabular-nums"
                        />
                      </div>
                      <div className="min-w-0">
                        <label
                          htmlFor={`${id}-quantity`}
                          className="mb-1 block text-xs font-semibold sm:sr-only"
                        >
                          Cantidad
                        </label>
                        <Input
                          id={`${id}-quantity`}
                          inputMode="decimal"
                          autoComplete="off"
                          value={row.quantity}
                          aria-invalid={Boolean(
                            found.quantity || (submitted && !counted.done),
                          )}
                          onChange={(e) =>
                            update(row.key, { quantity: e.target.value })
                          }
                          className="h-10 tabular-nums"
                        />
                      </div>
                      <div className="max-sm:hidden">{remove}</div>
                    </div>
                    {[found.lotCode, found.expiresOn, found.quantity].map(
                      (message) =>
                        message && (
                          <p key={message} className="text-xs text-destructive">
                            {message}
                          </p>
                        ),
                    )}
                    {row.expiresOn && row.expiresOn < today && (
                      <p className="flex items-center gap-1.5 text-xs font-semibold text-destructive">
                        <AlertTriangleIcon
                          aria-hidden="true"
                          className="size-3.5"
                        />
                        Ya venció: no se podrá vender.
                      </p>
                    )}
                    {clash && (
                      <div role="alert" className="flex flex-col gap-1.5">
                        <p className="text-xs font-semibold text-destructive">
                          {clash.lotCode} ya existe con vencimiento{' '}
                          {formatShortDate(clash.expiresOn)}.
                        </p>
                        <Button
                          type="button"
                          variant="outline"
                          className="h-10 self-start"
                          onClick={() =>
                            update(row.key, { expiresOn: clash.expiresOn })
                          }
                        >
                          Usar esa fecha
                        </Button>
                      </div>
                    )}
                  </div>
                )
              })}
              <Button
                type="button"
                variant="ghost"
                className="h-10 self-start text-monte"
                onClick={() => {
                  const left = remainingMilli(rows, location.milli)
                  change(location, [
                    ...rows,
                    {
                      key: crypto.randomUUID(),
                      lotCode: '',
                      expiresOn: '',
                      quantity:
                        left > 0n
                          ? formatDecimalInput(milliToQtyString(left))
                          : '',
                    },
                  ])
                }}
              >
                <PlusIcon data-icon="inline-start" />
                Agregar otro lote
              </Button>
              {counter(location, single ? 'max-sm:hidden' : '')}
            </section>
          )
        })}

        {notice && (
          <p role="alert" className="text-sm text-destructive">
            {notice}
          </p>
        )}
      </fieldset>

      <div className="flex shrink-0 flex-col gap-2 border-t border-border bg-card px-4 py-3.5 sm:px-5">
        {single && counter(stock[0], 'sm:hidden')}
        <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <Button
            type="button"
            variant="outline"
            className="h-10"
            disabled={pending}
            onClick={onBack}
          >
            Cancelar
          </Button>
          <Button type="submit" className="h-10" disabled={pending}>
            {pending && <Spinner data-icon="inline-start" />}
            Activar lotes
          </Button>
        </div>
      </div>
    </form>
  )
}
