import { useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { type FormEvent, useRef, useState } from 'react'
import { MoneyField } from '@/components/cash/money-field'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
import { SupervisorApprovalFields } from '@/components/inventory/supervisor-approval-fields'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { FieldError } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import { type Approval, approvalErrors, EMPTY_APPROVAL } from '@/lib/approval'
import {
  CASH_OVER_LIMIT,
  parseCashInput,
  UNCONFIRMED_MOVEMENT_KEY,
} from '@/lib/cash'
import { formatCop } from '@/lib/money'
import type { Role } from '@/lib/roles'
import { isUnconfirmed, pinErrorMessage } from '@/lib/write-errors'
import {
  cashErrorMessage,
  depositCash,
  isRepeatedMovement,
  stillUnconfirmed,
  withdrawCash,
} from '@/providers/cash-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import { getSupervisors } from '@/providers/users-provider'

const MAX_REASON = 200

const COPY = {
  in: {
    title: 'Entrada de efectivo',
    description: 'Dinero que metes a la caja y no viene de una venta.',
    placeholder: 'Sencillo del banco',
    saved: 'Entrada registrada',
  },
  out: {
    title: 'Retiro de efectivo',
    description: 'Dinero que sacas de la caja.',
    placeholder: 'Pago de domicilio',
    saved: 'Retiro registrado',
  },
}

/** Moves cash by hand. Mount it only while open, so the PIN goes away with it. */
export function CashMovementDialog({
  kind,
  sessionId,
  role,
  onClose,
  onSaved,
  finalFocus,
}: {
  kind: 'in' | 'out'
  sessionId: string
  role: Role
  onClose: () => void
  onSaved: (message: string) => void
  finalFocus: () => HTMLElement | null
}) {
  const copy = COPY[kind]
  const { mutate: checkError } = useOnError()
  const [amount, setAmount] = useState('')
  const [reason, setReason] = useState('')
  const [approval, setApproval] = useState<Approval>(EMPTY_APPROVAL)
  // A retry keeps the ID, so the cash never moves twice.
  const [id] = useState(() => crypto.randomUUID())
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [unconfirmed, setUnconfirmed] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [pinError, setPinError] = useState<string | null>(null)
  const amountRef = useRef<HTMLInputElement>(null)
  const reasonRef = useRef<HTMLInputElement>(null)
  const pinRef = useRef<HTMLInputElement>(null)
  const submitRef = useRef<HTMLButtonElement>(null)

  const { cents, overLimit } = parseCashInput(amount)
  const needsApproval = kind === 'out' && role === 'cashier'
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
  const amountError = overLimit
    ? CASH_OVER_LIMIT
    : cents === null || cents === 0
      ? 'Escribe un valor mayor a $ 0. Ejemplo: 20.000'
      : undefined
  const reasonError = !reason.trim()
    ? 'Escribe el motivo.'
    : reason.trim().length > MAX_REASON
      ? `Usa máximo ${MAX_REASON} caracteres.`
      : undefined

  // Without an answer the ID must survive, or a retry could move cash twice.
  const locked = pending || unconfirmed

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending || nobodyApproves) return
    setSubmitted(true)
    setFormError(null)
    if (amountError || cents === null) return amountRef.current?.focus()
    if (reasonError) return reasonRef.current?.focus()
    if (needsApproval && (pinFields.userId || pinFields.pin)) {
      return pinRef.current?.focus()
    }

    // Disabling the focused field would send the focus to the page.
    submitRef.current?.focus()
    setPending(true)
    setPinError(null)
    try {
      const movement = { id, amountCents: cents, reason: reason.trim() }
      if (kind === 'in') await depositCash(sessionId, movement)
      else {
        await withdrawCash(sessionId, movement, needsApproval ? approval : null)
      }
      onSaved(copy.saved)
    } catch (err) {
      if (unconfirmed && getCatalogErrorStatus(err) === 401) {
        sessionStorage.setItem(UNCONFIRMED_MOVEMENT_KEY, '1')
      }
      checkError(err)
      if (isRepeatedMovement(err)) {
        onSaved(copy.saved)
        return
      }
      const pinMessage = pinErrorMessage(err)
      setPending(false)
      setUnconfirmed(stillUnconfirmed(err, unconfirmed))
      if (pinMessage) {
        setPinError(pinMessage)
        setApproval((previous) => ({ ...previous, pin: '' }))
        pinRef.current?.focus()
      } else if (!isUnconfirmed(err)) {
        setFormError(cashErrorMessage(err))
      }
    }
  }

  return (
    <Dialog
      open
      disablePointerDismissal
      onOpenChange={(open) => {
        if (!open && !locked) onClose()
      }}
    >
      <DialogContent
        finalFocus={finalFocus}
        showCloseButton={!locked}
        className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg"
      >
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex min-w-0 flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>{copy.title}</DialogTitle>
            <DialogDescription>{copy.description}</DialogDescription>
          </DialogHeader>

          <fieldset disabled={locked} className="flex flex-col gap-4">
            <MoneyField
              label="Valor"
              ref={amountRef}
              value={amount}
              autoFocus
              onChange={setAmount}
              error={submitted ? amountError : undefined}
            />
            <ReasonField
              ref={reasonRef}
              value={reason}
              onChange={setReason}
              placeholder={copy.placeholder}
              error={submitted ? reasonError : undefined}
            />
          </fieldset>
          {needsApproval && (
            <SupervisorApprovalFields
              role={role}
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
          )}

          {unconfirmed && (
            <PaperNote>
              No sabemos si quedó registrado. Toca Reintentar: si ya estaba
              guardado, no se repite. Si cierras, no lo registres otra vez sin
              que un administrador revise el turno.
            </PaperNote>
          )}
          {formError && <FieldError>{formError}</FieldError>}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={onClose}
            >
              {unconfirmed ? 'Cerrar' : 'Cancelar'}
            </Button>
            <Button
              ref={submitRef}
              type="submit"
              disabled={pending || nobodyApproves}
              focusableWhenDisabled={pending}
              className="aria-disabled:opacity-50"
            >
              {pending && <Spinner data-icon="inline-start" />}
              {unconfirmed
                ? 'Reintentar'
                : cents
                  ? `Registrar ${formatCop(cents)}`
                  : 'Registrar'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
