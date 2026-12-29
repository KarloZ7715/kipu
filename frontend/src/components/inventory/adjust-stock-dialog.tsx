import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { PlusIcon } from 'lucide-react'
import { type FormEvent, useEffect, useId, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
import { SupervisorApprovalFields } from '@/components/inventory/supervisor-approval-fields'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { type Approval, approvalErrors, EMPTY_APPROVAL } from '@/lib/approval'
import { formatShortDate } from '@/lib/dates'
import {
  milliToQtyString,
  parseApiDecimalToMicros,
  parseQtyToMilli,
} from '@/lib/kardex'
import { formatDecimalInput, getBaseUnitShortLabel } from '@/lib/money'
import {
  type AdjustReason,
  type Direction,
  formatMilli,
  needsApproval,
  parseQuantityInput,
  projectStock,
  type ReasonCode,
  reasonOptions,
  routeAdjustment,
  stockBalances,
} from '@/lib/stock'
import { cn } from '@/lib/utils'
import { isUnconfirmed, pinErrorMessage } from '@/lib/write-errors'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  adjustStock,
  disposeBatch,
  getProductBatches,
  type ProductBatches,
} from '@/providers/inventory-provider'
import { fieldProblems } from '@/providers/purchasing-provider'

type Preselection = {
  preferredLocationId?: string
  preferredBatchId?: string
  preferredReason?: AdjustReason
  /** Stock in base units to start with, as the API writes it. */
  preferredQuantity?: string
}

type AdjustStockDialogProps = Preselection & {
  open: boolean
  onOpenChange: (open: boolean) => void
  productId: string
  /** Called once the adjustment is recorded. */
  onSaved?: () => void
}

export function AdjustStockDialog({
  open,
  onOpenChange,
  ...props
}: AdjustStockDialogProps) {
  // While a write is in flight or unconfirmed, Escape, outside clicks and the X
  // must not close the dialog: the retry ID would be lost. "Cerrar" still does.
  const [locked, setLocked] = useState(false)

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (next || !locked) onOpenChange(next)
      }}
    >
      <DialogContent
        showCloseButton={!locked}
        className="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden overscroll-contain p-0 sm:max-w-lg"
      >
        <AdjustStockContent
          {...props}
          onLockedChange={setLocked}
          onClose={() => onOpenChange(false)}
        />
      </DialogContent>
    </Dialog>
  )
}

type ContentProps = Preselection & {
  productId: string
  onSaved?: () => void
  onClose: () => void
  onLockedChange: (locked: boolean) => void
}

const footerClass =
  'flex shrink-0 flex-col-reverse gap-2 border-t border-border bg-muted/50 px-5 py-4 sm:flex-row sm:justify-end'

/** Mounted only while the dialog is open, so the PIN goes away with it. */
function AdjustStockContent(props: ContentProps) {
  const { data, isError, refetch } = useQuery({
    queryKey: ['product-batches', props.productId],
    queryFn: () => getProductBatches(props.productId),
    retry: false,
  })

  return (
    <>
      <DialogHeader className="gap-1.5 px-5 pt-5 pr-12">
        <DialogTitle className="text-[17px] leading-6 font-extrabold tracking-tight">
          Ajustar stock
        </DialogTitle>
        <DialogDescription className="text-pretty">
          {data?.product_name ?? 'Cargando producto…'}
        </DialogDescription>
      </DialogHeader>
      {data && stockBalances(data).length > 0 ? (
        <AdjustForm {...props} stock={data} />
      ) : (
        <>
          <div className="px-5 py-4">
            {data ? (
              <p className="text-sm text-muted-foreground">
                Este producto no tiene lotes. Recíbelo con una compra para poder
                ajustarlo.
              </p>
            ) : isError ? (
              <div role="alert" className="flex flex-col items-center gap-3">
                <h2 className="text-center font-hand text-[27px] leading-[30px] font-bold text-monte">
                  No pudimos cargar el stock
                </h2>
                <Button variant="outline" onClick={() => refetch()}>
                  Reintentar
                </Button>
              </div>
            ) : (
              <div aria-busy="true" className="flex flex-col gap-4">
                <span className="sr-only" role="status">
                  Cargando stock
                </span>
                <Skeleton className="h-24 w-full" />
                <Skeleton className="h-10 w-full" />
              </div>
            )}
          </div>
          <div className={footerClass}>
            <Button variant="outline" size="lg" onClick={props.onClose}>
              Cancelar
            </Button>
          </div>
        </>
      )}
    </>
  )
}

function unique<T>(rows: readonly T[], key: (row: T) => string): T[] {
  return [...new Map(rows.map((row) => [key(row), row])).values()]
}

function AdjustForm({
  productId,
  stock,
  preferredLocationId,
  preferredBatchId,
  preferredReason,
  preferredQuantity,
  onSaved,
  onClose,
  onLockedChange,
}: ContentProps & { stock: ProductBatches }) {
  const { data: user } = useGetIdentity<Principal>()
  const queryClient = useQueryClient()
  const refreshStock = useRefreshStock()
  const navigate = useNavigate()
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const quantityId = useId()
  const quantityRef = useRef<HTMLInputElement>(null)
  const pinRef = useRef<HTMLInputElement>(null)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const byLot = stock.requires_lot
  const unit = getBaseUnitShortLabel(stock.base_unit)
  const balances = stockBalances(stock)
  const locations = unique(balances, (b) => b.location_id)
  const lots = unique(balances, (b) => b.batch_id ?? '')

  const [locationId, setLocationId] = useState(
    preferredLocationId ?? locations[0].location_id,
  )
  const [batchId, setBatchId] = useState(
    preferredBatchId ?? (byLot && lots.length === 1 ? lots[0].batch_id : null),
  )
  const [direction, setDirection] = useState<Direction>('out')
  const [picked, setPicked] = useState<AdjustReason | null>(
    preferredReason ?? null,
  )
  const [quantity, setQuantity] = useState(() =>
    preferredQuantity ? formatDecimalInput(preferredQuantity) : '',
  )
  const [note, setNote] = useState('')
  const [noteOpen, setNoteOpen] = useState(false)
  const [approval, setApproval] = useState<Approval>(EMPTY_APPROVAL)
  const [id, setId] = useState(() => crypto.randomUUID())
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [unconfirmed, setUnconfirmed] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [pinError, setPinError] = useState<string | null>(null)
  /** A rejected PIN can be typed again even while the rest stays frozen. */
  const [pinRejected, setPinRejected] = useState(false)
  /** The stock the server reported when it refused the quantity. */
  const [available, setAvailable] = useState<{
    key: string
    quantity: string
  } | null>(null)

  const lot = byLot ? lots.find((b) => b.batch_id === batchId) : undefined
  // An empty location is the zero balance of a product without movements.
  const isSelected = (b: ProductBatches['batches'][number]) =>
    (!locationId || b.location_id === locationId) &&
    (!byLot || b.batch_id === batchId)
  const balance = balances.find(isSelected)
  const balanceKey = `${locationId}:${batchId ?? ''}`
  const today =
    available?.key === balanceKey
      ? available.quantity
      : (balance?.quantity ?? '0.000')
  const todayMilli = parseQtyToMilli(today)

  const options = reasonOptions(direction, {
    requiresLot: byLot,
    isExpired: Boolean(lot?.is_expired),
  })
  const reason = options.find((o) => o.code === picked && !o.disabled)?.code
  const route = reason ? routeAdjustment(direction, reason, byLot) : null
  const approving = Boolean(user && needsApproval(user.role, route))

  const typed = parseQuantityInput(quantity)
  const projection =
    typed !== null && (!byLot || batchId)
      ? projectStock(todayMilli, direction, typed)
      : null
  const exceeds = Boolean(projection?.exceeds)
  const returning = reason === 'supplier_return'
  const noteRequired = reason === 'other' || returning
  const noteShown = noteRequired || noteOpen || Boolean(note) || !approving

  const pinFields = approvalErrors(approval)
  const errors = {
    batch: submitted && byLot && !batchId ? 'Elige un lote.' : undefined,
    reason: submitted && !reason ? 'Elige un motivo.' : undefined,
    quantity: exceeds && !unconfirmed
      ? `Solo quedan ${formatMilli(todayMilli > 0n ? todayMilli : 0n)} ${unit} disponibles. No puedes bajar el stock de cero.`
      : submitted && (typed === null || typed <= 0n)
        ? 'Escribe una cantidad mayor a 0, sin puntos de miles.'
        : undefined,
    note:
      submitted && noteRequired && !note.trim()
        ? returning
          ? 'Escribe la nota de la devolución.'
          : 'Escribe la nota para el motivo Otro.'
        : undefined,
  }
  const approvalShownErrors = {
    userId: submitted ? pinFields.userId : undefined,
    pin: pinError ?? (submitted ? pinFields.pin : undefined),
  }

  /** A changed request is a new one; a retry keeps its ID. */
  const edited = () => {
    setId(crypto.randomUUID())
    setNotice(null)
    setSubmitted(false)
  }

  useEffect(() => {
    onLockedChange(pending || unconfirmed)
    return () => onLockedChange(false)
  }, [pending, unconfirmed, onLockedChange])

  /** Points at the cost correction when stock came in without a cost. */
  const announceSaved = async () => {
    const canSeeCosts = user?.role === 'owner' || user?.role === 'admin'
    let free = false
    if (direction === 'in' && canSeeCosts) {
      const fresh = await queryClient
        .fetchQuery({
          queryKey: ['product-batches', productId],
          queryFn: () => getProductBatches(productId),
          staleTime: 0,
        })
        .catch(() => null)
      const cost = fresh?.batches.find(isSelected)?.avg_cost
      free = cost !== undefined && parseApiDecimalToMicros(cost) === 0n
    }
    if (free) {
      showSuccess('Ajuste guardado. El costo promedio está en $0.', {
        label: 'Corregir costo',
        onClick: () =>
          void navigate(
            `/catalogo/productos/${productId}/kardex?corregir=1`,
          ),
      })
    } else {
      showSuccess(
        returning
          ? 'Devolución registrada'
          : route?.endpoint === 'batch-disposals'
            ? 'Baja registrada'
            : 'Ajuste guardado',
      )
    }
  }

  const succeed = () => {
    refreshStock()
    if (!mounted.current) return
    setPending(false)
    void announceSaved()
    onSaved?.()
    onClose()
  }

  const fail = (err: unknown) => {
    if (isUnconfirmed(err)) {
      setUnconfirmed(true)
      return
    }
    const status = getCatalogErrorStatus(err)
    const problem = fieldProblems(err)[0]
    // A repeated disposal is refused once the first one is recorded.
    if (
      status === 409 &&
      problem?.location === 'body.id' &&
      route?.endpoint === 'batch-disposals'
    ) {
      succeed()
      return
    }
    const wrongPin = pinErrorMessage(err)
    if (wrongPin) {
      // Still unconfirmed if this was a retry: only the PIN is asked again.
      setApproval((previous) => ({ ...previous, pin: '' }))
      setPinError(wrongPin)
      setPinRejected(true)
      requestAnimationFrame(() => pinRef.current?.focus())
      return
    }
    setUnconfirmed(false)
    const value = problem?.value as { available?: string } | undefined
    if (status === 409 && problem?.location === 'body.quantity') {
      if (value?.available) {
        setAvailable({ key: balanceKey, quantity: value.available })
      }
      void queryClient.invalidateQueries({
        queryKey: ['product-batches', productId],
      })
      setSubmitted(true)
      requestAnimationFrame(() => quantityRef.current?.focus())
      return
    }
    if (status === 401) {
      checkError(err)
      setNotice('Tu sesión expiró. Inicia sesión de nuevo.')
    } else if (status === 403) {
      setNotice('Tu rol no permite este ajuste o falta la aprobación.')
    } else if (status === 409 && problem?.location === 'body.batch_id') {
      void queryClient.invalidateQueries({
        queryKey: ['product-batches', productId],
      })
      setNotice(
        'Ese lote ya no se puede ajustar así. Si venció, regístralo como baja.',
      )
    } else {
      setNotice('No pudimos guardar el ajuste. Revisa los datos.')
    }
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setPinError(null)
    setPinRejected(false)
    if (
      !balance ||
      !reason ||
      !route ||
      typed === null ||
      typed <= 0n ||
      // A retry may find the stock already taken out by the first attempt.
      (!unconfirmed && exceeds) ||
      (noteRequired && !note.trim()) ||
      (approving && (pinFields.userId || pinFields.pin))
    ) {
      return
    }
    const shared = {
      id,
      ...(locationId ? { location_id: locationId } : {}),
      quantity: milliToQtyString(typed),
    }
    const pin = { user_id: approval.userId, pin: approval.pin }
    setPending(true)
    try {
      if (route.endpoint === 'batch-disposals') {
        await disposeBatch({
          ...shared,
          batch_id: balance.batch_id!,
          ...(route.kind === 'writeoff'
            ? { kind: route.kind, reason_code: route.reasonCode }
            : { kind: route.kind }),
          ...(note.trim() ? { reason: note.trim() } : {}),
          approval: pin,
        })
      } else {
        await adjustStock({
          ...shared,
          product_id: productId,
          ...(balance.batch_id ? { batch_id: balance.batch_id } : {}),
          type: route.type,
          // Only a disposal takes a return.
          reason_code: reason as ReasonCode,
          ...(note.trim() ? { note: note.trim() } : {}),
          ...(approving ? { approval: pin } : {}),
        })
      }
      succeed()
    } catch (err) {
      if (!mounted.current) return
      setPending(false)
      fail(err)
    }
  }

  const lotItems = lots.map((b) => ({
    value: b.batch_id!,
    label: b.lot_code ?? '',
  }))
  const locationItems = locations.map((b) => ({
    value: b.location_id,
    label: b.location_name,
  }))
  const frozen = pending || unconfirmed

  return (
    <form
      onSubmit={submit}
      noValidate
      inert={pending}
      className="flex min-h-0 flex-1 flex-col"
    >
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
        {unconfirmed && (
          <PaperNote>
            No pudimos confirmar si el ajuste se guardó. Reintenta sin cambiar
            los datos para no aplicarlo dos veces.
          </PaperNote>
        )}
        <fieldset disabled={frozen} className="flex min-w-0 flex-col gap-4">
          {(byLot || locations.length > 1) && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              {byLot && (
                <Field data-invalid={errors.batch ? true : undefined}>
                  <FieldLabel htmlFor={`${quantityId}-lot`}>Lote</FieldLabel>
                  <Select
                    items={lotItems}
                    value={batchId}
                    disabled={frozen}
                    onValueChange={(value) => {
                      setBatchId(value)
                      edited()
                    }}
                  >
                    <SelectTrigger
                      id={`${quantityId}-lot`}
                      className="h-10! w-full bg-card"
                    >
                      <SelectValue placeholder="Elige lote" />
                    </SelectTrigger>
                    <SelectContent alignItemWithTrigger={false}>
                      <SelectGroup>
                        {lots.map((b) => {
                          const here = stock.batches.find(
                            (x) =>
                              x.batch_id === b.batch_id &&
                              x.location_id === locationId,
                          )
                          return (
                            <SelectItem key={b.batch_id} value={b.batch_id!}>
                              <span className="font-mono">{b.lot_code}</span>
                              {b.expires_on && (
                                <span className="text-muted-foreground">
                                  vence {formatShortDate(b.expires_on)}
                                </span>
                              )}
                              {b.is_expired && (
                                <span className="rounded-full bg-destructive-tint px-2 text-[11px] font-semibold text-destructive">
                                  Vencido
                                </span>
                              )}
                              <span className="tabular-nums">
                                {formatMilli(
                                  parseQtyToMilli(here?.quantity ?? '0'),
                                )}{' '}
                                {unit}
                              </span>
                            </SelectItem>
                          )
                        })}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                  {errors.batch && <FieldError>{errors.batch}</FieldError>}
                </Field>
              )}
              {locations.length > 1 && (
                <Field>
                  <FieldLabel htmlFor={`${quantityId}-location`}>
                    Sede
                  </FieldLabel>
                  <Select
                    items={locationItems}
                    value={locationId}
                    disabled={frozen}
                    onValueChange={(value) => {
                      if (value) setLocationId(value)
                      edited()
                    }}
                  >
                    <SelectTrigger
                      id={`${quantityId}-location`}
                      className="h-10! w-full bg-card"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent alignItemWithTrigger={false}>
                      <SelectGroup>
                        {locationItems.map((item) => (
                          <SelectItem key={item.value} value={item.value}>
                            {item.label}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </Field>
              )}
            </div>
          )}

          <ToggleGroup
            aria-label="Sentido del ajuste"
            value={[direction]}
            disabled={frozen}
            onValueChange={(values) => {
              if (!values[0]) return
              setDirection(values[0] as Direction)
              setPicked(null)
              edited()
            }}
            spacing={1}
            className="w-full"
          >
            <ToggleGroupItem value="out" variant="outline" className="h-10 flex-1">
              Sale
            </ToggleGroupItem>
            <ToggleGroupItem value="in" variant="outline" className="h-10 flex-1">
              Entra
            </ToggleGroupItem>
          </ToggleGroup>

          <Field data-invalid={errors.reason ? true : undefined}>
            <FieldLabel id={`${quantityId}-reason`}>Motivo</FieldLabel>
            <ToggleGroup
              aria-labelledby={`${quantityId}-reason`}
              value={reason ? [reason] : []}
              disabled={frozen}
              onValueChange={(values) => {
                const next = values[0] as AdjustReason | undefined
                if (!next) return
                setPicked(next)
                edited()
              }}
              spacing={2}
              className="w-full flex-wrap"
            >
              {options.map((option) => (
                <ToggleGroupItem
                  key={option.code}
                  value={option.code}
                  disabled={option.disabled}
                  variant="outline"
                  className="h-10 rounded-full px-3.5"
                >
                  {option.label}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
            {options.some((o) => o.disabled) && (
              <p className="text-xs text-muted-foreground">
                Un lote vencido solo sale como baja o devolución.
              </p>
            )}
            {errors.reason && <FieldError>{errors.reason}</FieldError>}
          </Field>

          <Field data-invalid={errors.quantity ? true : undefined}>
            <FieldLabel htmlFor={quantityId}>Cantidad ({unit})</FieldLabel>
            <Input
              id={quantityId}
              ref={quantityRef}
              name="quantity"
              inputMode="decimal"
              autoComplete="off"
              value={quantity}
              aria-invalid={errors.quantity ? true : undefined}
              aria-describedby={
                errors.quantity ? `${quantityId}-error` : undefined
              }
              onChange={(e) => {
                setQuantity(e.target.value)
                edited()
              }}
              className="h-11 bg-card text-[20px] font-extrabold tabular-nums md:text-[20px]"
            />
            {errors.quantity && (
              <FieldError id={`${quantityId}-error`}>
                {errors.quantity}
              </FieldError>
            )}
          </Field>

          <dl
            aria-live="polite"
            className="grid grid-cols-1 items-center gap-1 rounded-lg border border-border bg-card px-3.5 py-3 sm:grid-cols-[1fr_auto_1.3fr] sm:gap-3"
          >
            <div className="min-w-0">
              <dt className="text-xs text-muted-foreground">Hoy</dt>
              <dd className="text-[22px] leading-7 font-extrabold break-words tabular-nums">
                {byLot && !batchId ? '–' : formatMilli(todayMilli)}
              </dd>
            </div>
            <span aria-hidden="true" className="hidden text-muted-foreground sm:block">
              →
            </span>
            <div className="min-w-0">
              <dt className="text-xs text-muted-foreground">Queda</dt>
              <dd
                className={cn(
                  'text-[22px] leading-7 font-extrabold break-words tabular-nums',
                  projection && projection.afterMilli < 0n && 'text-destructive',
                )}
              >
                {projection ? formatMilli(projection.afterMilli) : '–'}
              </dd>
            </div>
          </dl>

          {noteShown ? (
            <ReasonField
              label={noteRequired ? 'Nota' : 'Nota (opcional)'}
              autoFocus={noteOpen}
              value={note}
              onChange={(value) => {
                setNote(value)
                edited()
              }}
              error={errors.note}
              placeholder={
                returning
                  ? 'Ej. Se devuelve al distribuidor con la factura'
                  : 'Ej. Se rompieron al descargar'
              }
            />
          ) : (
            <Button
              type="button"
              variant="ghost"
              className="h-10 self-start text-monte"
              onClick={() => setNoteOpen(true)}
            >
              <PlusIcon data-icon="inline-start" />
              Agregar nota
            </Button>
          )}
        </fieldset>

        {approving && user && (
          <fieldset
            disabled={pending || (unconfirmed && !pinRejected)}
            className="min-w-0"
          >
            <SupervisorApprovalFields
              role={user.role}
              value={approval}
              onChange={(next) => {
                setApproval(next)
                setPinError(null)
              }}
              errors={approvalShownErrors}
              pinRef={pinRef}
            />
          </fieldset>
        )}

        {notice && (
          <p role="alert" className="text-sm text-destructive">
            {notice}
          </p>
        )}
      </div>

      <div className={footerClass}>
        <Button
          type="button"
          variant={unconfirmed ? 'ghost' : 'outline'}
          size="lg"
          disabled={pending}
          onClick={() => {
            if (unconfirmed) refreshStock()
            onClose()
          }}
        >
          {unconfirmed ? 'Cerrar' : 'Cancelar'}
        </Button>
        <Button type="submit" size="lg" disabled={pending}>
          {pending && <Spinner data-icon="inline-start" />}
          {unconfirmed
            ? 'Reintentar'
            : returning
              ? 'Registrar devolución'
              : route?.endpoint === 'batch-disposals'
                ? 'Dar de baja'
                : 'Guardar ajuste'}
        </Button>
      </div>
    </form>
  )
}
