import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { formatShortDate } from '@/lib/dates'
import {
  computeValueDeltaCents,
  formatCostMicros,
  formatCostPair,
  formatMicrosToApiDecimal,
  formatQuantityParts,
  MAX_COST_MICROS,
  parseApiDecimalToMicros,
  parseCostInputToMicros,
  parseQtyToMilli,
} from '@/lib/kardex'
import { getBaseUnitShortLabel } from '@/lib/money'
import { cn } from '@/lib/utils'
import type { CatalogHttpError } from '@/providers/data-provider'
import {
  adjustProductCost,
  getProductBatches,
  type ProductBatch,
  type ProductBatches,
} from '@/providers/inventory-provider'

type CostAdjustmentFormProps = {
  productId: string
  preferredLocationId?: string
  preferredBatchId?: string | null
  /** Label of the button that leaves once the cost turns out to be saved. */
  doneLabel: string
  footerClassName?: string
  onCancel: () => void
  /** Called with the formatted cost now in force. */
  onSaved: (formattedCost: string) => void
}

const balanceKey = (b: ProductBatch) => `${b.location_id}:${b.batch_id ?? ''}`

const footerClass =
  'flex shrink-0 flex-col-reverse gap-2 border-t border-border px-5 py-4 sm:flex-row sm:justify-end'

function correctable(stock: ProductBatches): ProductBatches['batches'] {
  return stock.requires_lot
    ? stock.batches
    : stock.batches.filter((b) => b.batch_id === null)
}

export function CostAdjustmentForm(props: CostAdjustmentFormProps) {
  const { data, isError, refetch } = useQuery({
    queryKey: ['product-batches', props.productId],
    queryFn: () => getProductBatches(props.productId),
    retry: false,
  })

  // Like stockBalances: once lots are off, the old empty ones take no changes.
  if (data && correctable(data).length > 0) {
    return <BalanceForm {...props} stock={data} reload={() => refetch()} />
  }

  return (
    <>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
        {data ? (
          <p className="text-sm text-muted-foreground">
            Este producto no tiene stock registrado para corregir.
          </p>
        ) : isError ? (
          <div role="alert" className="flex flex-col items-start gap-3">
            <p className="text-sm text-foreground">
              No pudimos cargar el stock de este producto.
            </p>
            <Button variant="outline" onClick={() => refetch()}>
              Reintentar
            </Button>
          </div>
        ) : (
          <div className="flex flex-col gap-4" aria-busy="true">
            <span className="sr-only" role="status">
              Cargando stock
            </span>
            <Skeleton className="h-32 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        )}
      </div>
      <div className={cn(footerClass, props.footerClassName)}>
        <Button variant="outline" size="lg" onClick={props.onCancel}>
          Cancelar
        </Button>
      </div>
    </>
  )
}

function BalanceForm({
  productId,
  preferredLocationId,
  preferredBatchId,
  doneLabel,
  footerClassName,
  onCancel,
  onSaved,
  stock,
  reload,
}: CostAdjustmentFormProps & {
  stock: ProductBatches
  reload: () => Promise<unknown>
}) {
  const queryClient = useQueryClient()
  const refreshStock = useRefreshStock()
  const { showPriceUpdated } = useKipuToast()
  const costId = useId()
  const balanceId = useId()
  const costRef = useRef<HTMLInputElement | null>(null)
  const reasonRef = useRef<HTMLInputElement | null>(null)
  const balanceRef = useRef<HTMLButtonElement | null>(null)
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const { requires_lot: byLot } = stock
  const batches = correctable(stock)
  const unit = getBaseUnitShortLabel(stock.base_unit)

  const [pickedKey, setPickedKey] = useState<string | null>(() => {
    // A lot is only preselected when the caller names that exact one.
    const match = batches.find(
      (b) =>
        b.location_id === preferredLocationId &&
        (!byLot || b.batch_id === preferredBatchId),
    )
    return match ? balanceKey(match) : null
  })
  const [costInput, setCostInput] = useState('')
  const [reason, setReason] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [alreadySaved, setAlreadySaved] = useState<string | null>(null)

  const balance =
    batches.length === 1
      ? batches[0]
      : batches.find((b) => balanceKey(b) === pickedKey)

  const currentRaw = balance?.avg_cost
  const current = currentRaw ? parseApiDecimalToMicros(currentRaw) : null
  const qtyMilli = balance ? parseQtyToMilli(balance.quantity) : 0n
  const parsed = parseCostInputToMicros(costInput)
  const next = parsed !== null && parsed <= MAX_COST_MICROS ? parsed : null
  const delta =
    current !== null && next !== null
      ? computeValueDeltaCents(qtyMilli, current, next)
      : null
  const unchanged = next !== null && next === current

  const findCostError = () => {
    // After a lost response the saved cost matches the input; that is not an error.
    if (unchanged && !alreadySaved) return 'Escribe un costo distinto al actual.'
    if (delta?.overflow) return 'El cambio en el valor supera el límite soportado.'
    if (!submitted) return undefined
    if (!costInput.trim()) return 'Escribe el nuevo costo.'
    if (next === null) return 'Escribe un valor válido, por ejemplo 1.850,50.'
  }
  const costError = findCostError()
  const reasonError =
    submitted && !reason.trim() ? 'Escribe el motivo.' : undefined
  const balanceError =
    submitted && !balance
      ? byLot
        ? 'Elige un lote.'
        : 'Elige una sede.'
      : undefined

  const pickBalance = (key: string | null) => {
    setPickedKey(key)
    setCostInput('')
    setNotice(null)
    setAlreadySaved(null)
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pending) return
    setSubmitted(true)
    if (!balance || !currentRaw) {
      balanceRef.current?.focus()
      return
    }
    if (next === null || unchanged || delta?.overflow) {
      costRef.current?.focus()
      return
    }
    if (!reason.trim()) {
      reasonRef.current?.focus()
      return
    }

    setPending(true)
    setNotice(null)
    try {
      const result = await adjustProductCost({
        product_id: productId,
        location_id: balance.location_id,
        batch_id: balance.batch_id ?? undefined,
        expected_avg_cost: currentRaw,
        new_unit_cost: formatMicrosToApiDecimal(next),
        reason: reason.trim(),
      })
      const pair = formatCostPair(
        result.avg_cost_before,
        result.avg_cost_after,
      )
      showPriceUpdated({ title: 'Costo corregido', ...pair })
      refreshStock()
      if (mountedRef.current) onSaved(pair.after)
    } catch (err) {
      const { statusCode, problemErrors } = err as Partial<CatalogHttpError>
      const conflict = statusCode === 409 ? problemErrors?.[0] : undefined
      const latest = (
        conflict?.value as { current_avg_cost?: string } | undefined
      )?.current_avg_cost

      if (latest) {
        queryClient.setQueryData<ProductBatches>(
          ['product-batches', productId],
          (cached) =>
            cached && {
              ...cached,
              batches: cached.batches.map((b) =>
                balanceKey(b) === balanceKey(balance)
                  ? { ...b, avg_cost: latest }
                  : b,
              ),
            },
        )
        refreshStock()
        if (!mountedRef.current) return
        const latestMicros = parseApiDecimalToMicros(latest)
        const formatted = formatCostPair(currentRaw, latest).after
        if (latestMicros === next) {
          setAlreadySaved(formatted)
          setNotice(
            `El costo ya está en ${formatted}. Es posible que tu corrección se haya guardado.`,
          )
        } else {
          setNotice(
            `El costo cambió mientras lo corregías. Ahora es ${formatted}. Revisa el nuevo valor antes de guardar.`,
          )
        }
      } else if (conflict?.location === 'body.batch_id') {
        refreshStock()
        await reload()
        if (!mountedRef.current) return
        pickBalance(null)
        setSubmitted(false)
        setNotice(
          'Cambió el control por lotes de este producto. Elige de nuevo qué corregir.',
        )
      } else if (!statusCode || statusCode >= 500) {
        refreshStock()
        if (!mountedRef.current) return
        setNotice(
          'No pudimos confirmar si se guardó. Intenta de nuevo: la corrección no se aplicará dos veces.',
        )
      } else {
        if (!mountedRef.current) return
        setNotice('No pudimos corregir el costo. Intenta de nuevo.')
      }
    } finally {
      if (mountedRef.current) setPending(false)
    }
  }

  const stocked = byLot ? batches.filter((b) => b.quantity !== '0.000') : batches
  const empty = byLot ? batches.filter((b) => b.quantity === '0.000') : []

  const renderOption = (b: ProductBatch) => (
    <SelectItem key={balanceKey(b)} value={balanceKey(b)} className="py-1.5">
      {byLot ? (
        <span className="flex flex-col gap-0.5">
          <span className="flex items-baseline gap-2">
            <span className="font-mono text-[13px] font-medium">
              {b.lot_code}
            </span>
            {b.expires_on && (
              <span
                className={cn(
                  'text-xs',
                  b.is_expired ? 'text-maiz-ink' : 'text-muted-foreground',
                )}
              >
                {b.is_expired ? 'Venció' : 'Vence'} el{' '}
                {formatShortDate(b.expires_on)}
              </span>
            )}
          </span>
          <span className="flex gap-3 text-xs text-foreground/80 tabular-nums">
            <span>{b.location_name}</span>
            <span>
              {formatQuantityParts(b.quantity).text}&nbsp;{unit}
            </span>
            {b.avg_cost && (
              <span>
                {formatCostMicros(parseApiDecimalToMicros(b.avg_cost))}
              </span>
            )}
          </span>
        </span>
      ) : (
        b.location_name
      )}
    </SelectItem>
  )

  const impact = () => {
    if (!balance) {
      return `Elige ${byLot ? 'un lote' : 'una sede'} para ver el impacto.`
    }
    const prefix =
      batches.length === 1 ? `En ${balance.location_name} hay` : 'Hay'
    const qty = `${formatQuantityParts(balance.quantity).text} ${unit}`
    const zeroNote =
      next === 0n && !unchanged
        ? ' Las próximas ventas quedarán con costo $\u00A00.'
        : ''

    if (qtyMilli === 0n) {
      return `No hay stock. El nuevo costo se usará en las próximas ventas.${zeroNote}`
    }
    if (qtyMilli < 0n) {
      return `El stock está en ${qty}. El valor del inventario no cambia.${zeroNote}`
    }
    if (!delta || delta.overflow || unchanged) return `${prefix} ${qty}.`

    const abs = delta.deltaCents < 0n ? -delta.deltaCents : delta.deltaCents
    return (
      <>
        {prefix} {qty}. El valor del inventario{' '}
        {abs === 0n ? (
          'no cambia'
        ) : (
          <>
            {delta.deltaCents > 0n ? 'sube' : 'baja'}{' '}
            <strong className="font-bold text-foreground">
              {formatCostMicros(abs * 10_000n)}
            </strong>
          </>
        )}
        .{zeroNote}
      </>
    )
  }

  return (
    <form
      noValidate
      onSubmit={submit}
      className="flex min-h-0 flex-1 flex-col"
    >
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
        {notice && <PaperNote>{notice}</PaperNote>}

        {batches.length > 1 && (
          <Field data-invalid={balanceError ? true : undefined}>
            <FieldLabel htmlFor={balanceId}>
              {byLot ? 'Lote' : 'Sede'}
            </FieldLabel>
            <Select
              value={balance ? balanceKey(balance) : null}
              onValueChange={(key) => pickBalance(key as string | null)}
            >
              <SelectTrigger
                id={balanceId}
                ref={balanceRef}
                aria-invalid={balanceError ? true : undefined}
                className="w-full bg-card data-[size=default]:h-10"
              >
                <SelectValue>
                  {!balance ? (
                    <span className="text-muted-foreground">
                      {byLot ? 'Elige un lote' : 'Elige una sede'}
                    </span>
                  ) : byLot ? (
                    <span className="font-mono font-medium">
                      {balance.lot_code}
                    </span>
                  ) : (
                    balance.location_name
                  )}
                </SelectValue>
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false} className="max-w-none">
                <SelectGroup>{stocked.map(renderOption)}</SelectGroup>
                {empty.length > 0 && (
                  <>
                    <SelectSeparator />
                    <SelectGroup>
                      <SelectLabel>Sin stock</SelectLabel>
                      {empty.map(renderOption)}
                    </SelectGroup>
                  </>
                )}
              </SelectContent>
            </Select>
            {balanceError && <FieldError>{balanceError}</FieldError>}
          </Field>
        )}

        <div className="rounded-lg border border-border bg-background p-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-[1fr_auto_1.3fr] sm:items-end">
            <div>
              <p className="text-xs text-muted-foreground">Hoy</p>
              <p className="flex items-center text-[22px] font-medium text-foreground tabular-nums sm:h-11">
                {current !== null && currentRaw
                  ? next !== null && !unchanged
                    ? formatCostPair(currentRaw, formatMicrosToApiDecimal(next))
                        .before
                    : formatCostMicros(current)
                  : '—'}
              </p>
            </div>
            <span
              aria-hidden="true"
              className="hidden h-11 items-center text-muted-foreground sm:flex"
            >
              →
            </span>
            <Field data-invalid={costError ? true : undefined} className="gap-0">
              <FieldLabel
                htmlFor={costId}
                className="text-xs font-normal text-muted-foreground"
              >
                Nuevo costo por {unit}
              </FieldLabel>
              <div className="relative">
                <span
                  aria-hidden="true"
                  className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[22px] font-extrabold text-muted-foreground"
                >
                  $
                </span>
                <Input
                  id={costId}
                  ref={costRef}
                  name="new_unit_cost"
                  inputMode="decimal"
                  autoComplete="off"
                  value={costInput}
                  aria-invalid={costError ? true : undefined}
                  aria-describedby={costError ? `${costId}-error` : undefined}
                  onChange={(e) => {
                    setCostInput(e.target.value)
                    setAlreadySaved(null)
                  }}
                  className="h-11 bg-card pl-8 text-[22px] font-extrabold tabular-nums md:text-[22px]"
                />
              </div>
            </Field>
          </div>
          {costError && (
            <FieldError id={`${costId}-error`} className="mt-2 sm:text-right">
              {costError}
            </FieldError>
          )}
          <p
            aria-live="polite"
            className="mt-3 min-h-12 border-t border-border pt-3 text-[13px] leading-[18px] text-pretty text-muted-foreground tabular-nums"
          >
            {impact()}
          </p>
        </div>

        <ReasonField
          ref={reasonRef}
          value={reason}
          onChange={setReason}
          error={reasonError}
          placeholder="Ej. La factura traía el descuento aparte"
        />
      </div>

      <div className={cn(footerClass, footerClassName)}>
        <Button
          variant="outline"
          size="lg"
          disabled={pending}
          onClick={onCancel}
        >
          Cancelar
        </Button>
        {alreadySaved ? (
          <Button
            key="done"
            size="lg"
            onClick={() => {
              refreshStock()
              onSaved(alreadySaved)
            }}
          >
            {doneLabel}
          </Button>
        ) : (
          <Button key="submit" type="submit" size="lg" disabled={pending}>
            {pending ? 'Corrigiendo…' : 'Corregir costo'}
          </Button>
        )}
      </div>
    </form>
  )
}
