import { useGetIdentity, useOnError } from '@refinedev/core'
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import {
  type FormEvent,
  type RefObject,
  useEffect,
  useId,
  useRef,
  useState,
} from 'react'
import { Link } from 'react-router'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
import { PurchaseSheetHeader } from '@/components/inventory/purchase-sheet-header'
import { SupervisorApprovalFields } from '@/components/inventory/supervisor-approval-fields'
import { Choice, StockRow } from '@/components/sales/return-fields'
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
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { type Approval, approvalErrors, EMPTY_APPROVAL } from '@/lib/approval'
import {
  PAYMENT_LABELS,
  type PaymentMethod,
  UNCONFIRMED_MOVEMENT_KEY,
} from '@/lib/cash'
import { formatCop } from '@/lib/money'
import type { Sale } from '@/lib/receipt'
import {
  buildRefunds,
  defaultRefundMethod,
  hasReference,
  NO_ENTRY,
  refundCents,
  refundMethods,
  type ReturnEntries,
  returnEverything,
  returnItems,
  returnKind,
  type SaleReturns,
} from '@/lib/returns'
import { isUnconfirmed, pinErrorMessage } from '@/lib/write-errors'
import type { Principal } from '@/providers/auth-provider'
import { getCashRegisters, stillUnconfirmed } from '@/providers/cash-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  createReturn,
  previewReturn,
  returnErrorMessage,
} from '@/providers/sales-provider'
import { getSupervisors } from '@/providers/users-provider'

const MAX_REASON = 200

/** Takes over closing the sheet; false lets it close. */
export type DismissGuard = (escape: boolean) => boolean

/** Returns part of a sale, or all of it, from a register that is open now. */
export function ReturnView({
  sale,
  returns,
  onBack,
  onSaved,
  onLock,
  dismissRef,
}: {
  sale: Sale
  returns: SaleReturns
  onBack: () => void
  onSaved: (message: string) => void
  /** Whether closing now could lose a return nobody confirmed. */
  onLock: (locked: boolean) => void
  dismissRef: RefObject<DismissGuard | null>
}) {
  const { data: user } = useGetIdentity<Principal>()
  // The identity becomes null when the session expires; the PIN must stay.
  const [role] = useState(user?.role)
  const { mutate: checkError } = useOnError()
  const queryClient = useQueryClient()
  // A retry keeps the ID, so nothing is given back twice.
  const [id] = useState(() => crypto.randomUUID())
  const [entries, setEntries] = useState<ReturnEntries>({})
  const [reason, setReason] = useState('')
  const [method, setMethod] = useState<PaymentMethod>(() =>
    defaultRefundMethod(sale),
  )
  const [reference, setReference] = useState('')
  const [pickedSession, setPickedSession] = useState('')
  const [approval, setApproval] = useState<Approval>(EMPTY_APPROVAL)
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  /** The request sent without an answer, to send it again as it was. */
  const [unconfirmed, setUnconfirmed] = useState<
    Parameters<typeof createReturn>[1] | null
  >(null)
  const [formError, setFormError] = useState<string | null>(null)
  const [pinError, setPinError] = useState<string | null>(null)
  const reasonRef = useRef<HTMLInputElement>(null)
  const pinRef = useRef<HTMLInputElement>(null)
  const submitRef = useRef<HTMLButtonElement>(null)
  const errorRef = useRef<HTMLDivElement>(null)
  const approvalRef = useRef<HTMLDivElement>(null)
  const [confirming, setConfirming] = useState<'void' | 'discard' | null>(null)
  /** Whether the dialog closed to send, which moves the focus itself. */
  const confirmedVoid = useRef(false)
  const referenceId = useId()

  const registers = useQuery({
    queryKey: ['cash-registers'],
    queryFn: getCashRegisters,
    staleTime: 0,
    retry: false,
  })
  const sessions = (registers.data ?? []).flatMap((register) =>
    register.open_session
      ? [{ value: register.open_session.id, label: register.name }]
      : [],
  )
  const sessionId =
    sessions.find((s) => s.value === pickedSession)?.value ??
    sessions[0]?.value ??
    ''

  // A refund must not change registers without anyone noticing.
  const [shownSession, setShownSession] = useState('')
  const [switched, setSwitched] = useState(false)
  if (sessionId && sessionId !== shownSession) {
    setShownSession(sessionId)
    setSwitched(
      shownSession !== '' && !sessions.some((s) => s.value === shownSession),
    )
  }

  const stock = returns.stock.filter((row) => row.remaining !== '0.000')
  const items = returnItems(stock, entries)
  const key = items?.length ? JSON.stringify(items) : ''
  const settledKey = useDebouncedValue(key, 250)
  const preview = useQuery({
    queryKey: ['return-preview', sale.id, returns.returns.length, settledKey],
    queryFn: () => previewReturn(sale.id, JSON.parse(settledKey)),
    enabled: settledKey !== '',
    placeholderData: keepPreviousData,
    staleTime: 0,
    retry: false,
  })
  // Only the amount for exactly what is on the screen can be submitted.
  const isSettled =
    key !== '' && key === settledKey && !preview.isPlaceholderData
  const due = isSettled ? preview.data?.due : undefined
  const queryError = preview.error ?? registers.error
  useEffect(() => {
    if (queryError) checkError(queryError)
  }, [queryError, checkError])

  const needsApproval = role === 'cashier'
  // Shares its data with SupervisorApprovalFields.
  const supervisors = useQuery({
    queryKey: ['supervisors'],
    queryFn: getSupervisors,
    enabled: needsApproval,
    staleTime: 0,
    retry: false,
  })
  const nobodyApproves = needsApproval && supervisors.data?.length === 0
  const pinFields = approvalErrors(approval)
  const reasonError = !reason.trim()
    ? 'Escribe el motivo.'
    : reason.trim().length > MAX_REASON
      ? `Usa máximo ${MAX_REASON} caracteres.`
      : undefined
  const kind = returnKind(returns, items ?? [])
  const locked = pending || unconfirmed !== null
  useEffect(() => {
    onLock(locked)
    return () => onLock(false)
  }, [locked, onLock])

  const dirty =
    Object.values(entries).some((entry) => entry.quantity.trim()) ||
    reason.trim() !== '' ||
    reference.trim() !== ''
  useEffect(() => {
    dismissRef.current = (escape) => {
      // The sheet already refuses to close while locked.
      if (locked) return false
      if (dirty) setConfirming('discard')
      else if (escape) onBack()
      else return false
      return true
    }
    return () => {
      dismissRef.current = null
    }
  }, [dismissRef, locked, dirty, onBack])

  // The submit button may disable now, which would drop the focus to the page.
  useEffect(() => {
    if (!formError) return
    errorRef.current?.focus()
    errorRef.current?.scrollIntoView({ block: 'nearest' })
  }, [formError])
  // On narrow screens the message would stay under the footer. A counter, so
  // the same message scrolls into view again.
  const [pinRejections, setPinRejections] = useState(0)
  useEffect(() => {
    if (pinRejections) {
      approvalRef.current?.scrollIntoView({ block: 'center' })
    }
  }, [pinRejections])

  const request =
    unconfirmed ??
    (due && items && sessionId
      ? {
          id,
          session_id: sessionId,
          kind,
          reason: reason.trim(),
          items,
          refunds: buildRefunds(due, method, reference),
        }
      : null)

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (pending || nobodyApproves || !request) return
    setSubmitted(true)
    setFormError(null)
    if (reasonError) return reasonRef.current?.focus()
    if (needsApproval && (pinFields.userId || pinFields.pin)) {
      setPinRejections((n) => n + 1)
      return pinRef.current?.focus()
    }
    // A retry was confirmed when it was first sent.
    if (request.kind === 'void' && !unconfirmed) {
      confirmedVoid.current = false
      return setConfirming('void')
    }
    void send(request)
  }

  const send = async (request: Parameters<typeof createReturn>[1]) => {
    // Disabling the focused field would send the focus to the page.
    submitRef.current?.focus()
    setPending(true)
    setPinError(null)
    try {
      await createReturn(sale.id, request, needsApproval ? approval : null)
      onSaved(
        request.kind === 'void' ? 'Venta anulada' : 'Devolución registrada',
      )
    } catch (err) {
      if (unconfirmed && getCatalogErrorStatus(err) === 401) {
        sessionStorage.setItem(UNCONFIRMED_MOVEMENT_KEY, '1')
      }
      checkError(err)
      const pinMessage = pinErrorMessage(err)
      setPending(false)
      setUnconfirmed(
        stillUnconfirmed(err, unconfirmed !== null) ? request : null,
      )
      if (pinMessage) {
        setPinError(pinMessage)
        setPinRejections((n) => n + 1)
        setApproval((previous) => ({ ...previous, pin: '' }))
        pinRef.current?.focus()
      } else if (!isUnconfirmed(err)) {
        setFormError(returnErrorMessage(err))
        for (const queryKey of [
          ['sale-returns', sale.id],
          ['return-preview', sale.id],
          ['cash-registers'],
        ]) {
          void queryClient.invalidateQueries({ queryKey })
        }
      }
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      noValidate
      className="flex min-h-0 flex-1 flex-col"
    >
      <PurchaseSheetHeader
        focusTitle
        back={
          locked ? undefined : { label: 'Volver al tiquete', onClick: onBack }
        }
        title={`Devolver venta N.º ${sale.sale_number}`}
        description="Escribe cuánto trae el cliente de cada producto."
      />

      <div className="min-h-0 flex-1 overflow-y-auto">
        <fieldset disabled={locked}>
          <div className="flex justify-end px-5 pt-3">
            <Button
              type="button"
              variant="outline"
              className="h-10"
              onClick={() => setEntries(returnEverything(stock, entries))}
            >
              Devolver todo
            </Button>
          </div>
          <ul>
            {stock.map((row) => (
              <StockRow
                key={row.allocation_id}
                item={sale.items.find((i) => i.id === row.sale_item_id)!}
                stock={row}
                entry={entries[row.allocation_id] ?? NO_ENTRY}
                onChange={(entry) =>
                  setEntries((previous) => ({
                    ...previous,
                    [row.allocation_id]: entry,
                  }))
                }
              />
            ))}
          </ul>
          <div className="flex flex-col gap-4 px-5 py-4">
            <ReasonField
              ref={reasonRef}
              value={reason}
              onChange={setReason}
              placeholder="Llegó dañado"
              error={submitted ? reasonError : undefined}
            />
            {(!due || due.money_cents > 0) && (
              <>
                <Choice
                  label="Cómo devuelves el dinero"
                  value={method}
                  options={refundMethods(sale).map((value) => ({
                    value,
                    label: PAYMENT_LABELS[value],
                  }))}
                  onChange={(next) => setMethod(next as PaymentMethod)}
                />
                {hasReference(method) && (
                  <Field>
                    <FieldLabel htmlFor={referenceId}>
                      Referencia (opcional)
                    </FieldLabel>
                    <Input
                      id={referenceId}
                      autoComplete="off"
                      maxLength={100}
                      value={reference}
                      onChange={(e) => setReference(e.target.value)}
                      className="h-10 bg-card"
                    />
                  </Field>
                )}
              </>
            )}
            {sessions.length > 1 && (
              <Choice
                label="Caja que devuelve"
                value={sessionId}
                options={sessions}
                onChange={setPickedSession}
              />
            )}
          </div>
        </fieldset>

        <div className="flex flex-col gap-4 px-5 pb-5">
          {registers.data && sessions.length === 0 && (
            <PaperNote>
              No hay ninguna caja abierta.{' '}
              <Link
                to="/caja"
                className="font-semibold text-monte underline underline-offset-4"
              >
                Abre un turno
              </Link>{' '}
              para devolver.
            </PaperNote>
          )}
          {needsApproval && (
            <div ref={approvalRef}>
              <SupervisorApprovalFields
                role="cashier"
                value={approval}
                onChange={(next) => {
                  setApproval(next)
                  setPinError(null)
                }}
                pinRef={pinRef}
                errors={{
                  userId: submitted ? pinFields.userId : undefined,
                  pin: pinError ?? (submitted ? pinFields.pin : undefined),
                }}
              />
            </div>
          )}
          {registers.isError && !registers.data && (
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <p>No pudimos cargar las cajas.</p>
              <Button
                type="button"
                variant="outline"
                onClick={() => void registers.refetch()}
              >
                Reintentar
              </Button>
            </div>
          )}
        </div>
      </div>

      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-border bg-card px-5 py-4">
        {/* Here, and not in the part that scrolls, so nobody misses them. */}
        {switched && !unconfirmed && sessions.length > 0 && (
          <div className="w-full">
            <PaperNote>
              La caja anterior se cerró; el reembolso saldrá de{' '}
              {sessions.find((s) => s.value === sessionId)?.label}.
            </PaperNote>
          </div>
        )}
        {(unconfirmed || formError) && (
          <div
            ref={errorRef}
            tabIndex={-1}
            className="w-full rounded outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {unconfirmed && (
              <PaperNote>
                No sabemos si quedó registrada. Toca Reintentar: si ya estaba
                guardada, no se repite.
              </PaperNote>
            )}
            {formError && <FieldError>{formError}</FieldError>}
          </div>
        )}
        <div className="min-w-0 text-sm" aria-live="polite">
          {key === '' ? (
            <p className="text-muted-foreground">Nada por devolver todavía</p>
          ) : preview.isError ? (
            <>
              <p>{returnErrorMessage(preview.error)}</p>
              <button
                type="button"
                className="min-h-10 font-semibold text-monte underline underline-offset-4"
                onClick={() => void preview.refetch()}
              >
                Calcular otra vez
              </button>
            </>
          ) : due ? (
            <>
              <p className="text-muted-foreground">Le devuelves</p>
              <p className="text-lg leading-6 font-extrabold tabular-nums">
                {formatCop(refundCents(due, method))}
              </p>
              {due.on_account_cents > 0 && (
                <p>Su deuda baja {formatCop(due.on_account_cents)}</p>
              )}
            </>
          ) : (
            <Skeleton className="h-11 w-28" />
          )}
        </div>
        <Button
          ref={submitRef}
          type="submit"
          size="lg"
          className="h-10 aria-disabled:opacity-50"
          disabled={pending || nobodyApproves || !request}
          focusableWhenDisabled={pending}
        >
          {pending && <Spinner data-icon="inline-start" />}
          {unconfirmed
            ? 'Reintentar'
            : key !== '' && kind === 'void'
              ? 'Anular venta'
              : 'Registrar devolución'}
        </Button>
      </div>

      <AlertDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
      >
        <AlertDialogContent finalFocus={() => !confirmedVoid.current}>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {confirming === 'discard'
                ? '¿Descartar esta devolución?'
                : `¿Anular la venta N.º ${sale.sale_number}?`}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {confirming === 'discard'
                ? 'Se pierde lo que escribiste.'
                : `Se anula la venta completa por ${formatCop(sale.total_cents)}. Esto no se puede deshacer.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>
              {confirming === 'discard' ? 'Seguir editando' : 'Cancelar'}
            </AlertDialogCancel>
            <AlertDialogAction
              type="button"
              variant="destructive"
              onClick={() => {
                setConfirming(null)
                if (confirming === 'discard') return onBack()
                if (!request) return
                confirmedVoid.current = true
                void send(request)
              }}
            >
              {confirming === 'discard' ? 'Descartar' : 'Anular venta'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </form>
  )
}
