import { useOnError } from '@refinedev/core'
import { type FormEvent, useRef, useState } from 'react'
import { Link } from 'react-router'
import { MoneyField } from '@/components/cash/money-field'
import { PaymentTotals } from '@/components/cash/payment-totals'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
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
import { formatCop, parseCopInputToCents } from '@/lib/money'
import { isUnconfirmed } from '@/lib/write-errors'
import {
  type CashClosing,
  cashErrorMessage,
  closeCashSession,
} from '@/providers/cash-provider'

// "Continuar" and the final button are in the same place, so a double click must
// not confirm a count that nobody can change.
const DOUBLE_CLICK_MS = 600

/**
 * Closes a session with a blind count: it never shows how much was expected.
 * Mount it only while open.
 */
export function CloseSessionDialog({
  sessionId,
  registerName,
  canSeeReport,
  onClose,
  onClosed,
}: {
  sessionId: string
  registerName: string
  canSeeReport: boolean
  onClose: () => void
  /** The session just closed. The dialog stays open with the summary. */
  onClosed: () => void
}) {
  const { mutate: checkError } = useOnError()
  const [counted, setCounted] = useState('')
  const [note, setNote] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [pending, setPending] = useState(false)
  const [unconfirmed, setUnconfirmed] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [closing, setClosing] = useState<CashClosing | null>(null)
  const countedRef = useRef<HTMLInputElement>(null)
  const confirmingSince = useRef(0)

  const cents = parseCopInputToCents(counted)
  const locked = pending || unconfirmed

  const close = async (amount: number) => {
    setPending(true)
    try {
      setClosing(await closeCashSession(sessionId, amount, note.trim()))
      onClosed()
    } catch (err) {
      checkError(err)
      setUnconfirmed(isUnconfirmed(err))
      if (!isUnconfirmed(err)) {
        setConfirming(false)
        setFormError(cashErrorMessage(err))
      }
    } finally {
      setPending(false)
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setFormError(null)
    if (cents === null) {
      countedRef.current?.focus()
    } else if (!confirming) {
      confirmingSince.current = performance.now()
      setConfirming(true)
    } else if (performance.now() - confirmingSince.current > DOUBLE_CLICK_MS) {
      void close(cents)
    }
  }

  if (closing) {
    return (
      <Dialog
        open
        disablePointerDismissal
        onOpenChange={(open) => {
          if (!open) onClose()
        }}
      >
        <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>Turno cerrado</DialogTitle>
            <DialogDescription>
              Contaste {formatCop(closing.counted_cash_cents ?? 0)} en{' '}
              {closing.register_name}.
            </DialogDescription>
          </DialogHeader>
          {closing.payments.length > 0 && (
            <section aria-labelledby="closing-payments">
              <h3 id="closing-payments" className="text-sm font-bold">
                Pagos que no fueron en efectivo
              </h3>
              <p className="mb-3 text-sm text-muted-foreground">
                Compara los digitales con tus comprobantes.
              </p>
              <PaymentTotals totals={closing.payments} />
            </section>
          )}
          <DialogFooter>
            {canSeeReport && (
              <Button
                variant="outline"
                nativeButton={false}
                render={<Link to={`/caja/turnos/${sessionId}`} />}
              >
                Ver resultado
              </Button>
            )}
            <Button onClick={onClose}>Listo</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    )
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
        showCloseButton={!locked}
        className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg"
      >
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex min-w-0 flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>
              {confirming ? '¿Cerrar el turno?' : `Cerrar ${registerName}`}
            </DialogTitle>
            <DialogDescription>
              {confirming
                ? 'Después no podrás cambiar el conteo ni vender en este turno.'
                : 'Cuenta todo el efectivo de la caja, incluida la base.'}
            </DialogDescription>
          </DialogHeader>

          {confirming && cents !== null ? (
            <p className="rounded-xl border border-border bg-card px-4 py-5 text-center text-2xl font-extrabold tabular-nums">
              {formatCop(cents)}
            </p>
          ) : (
            <>
              <MoneyField
                label="Efectivo contado"
                ref={countedRef}
                value={counted}
                autoFocus
                onChange={setCounted}
                error={
                  submitted && cents === null
                    ? 'Escribe cuánto contaste, o 0 si no hay nada.'
                    : undefined
                }
              />
              <ReasonField
                label="Nota (opcional)"
                value={note}
                onChange={setNote}
                placeholder="Se dañó un billete"
              />
            </>
          )}

          {unconfirmed && (
            <PaperNote>
              No sabemos si el turno se cerró. Toca Reintentar para confirmarlo.
            </PaperNote>
          )}
          {formError && <FieldError>{formError}</FieldError>}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={() => {
                if (confirming && !unconfirmed) setConfirming(false)
                else onClose()
              }}
            >
              {unconfirmed
                ? 'Cerrar ventana'
                : confirming
                  ? 'Volver a contar'
                  : 'Cancelar'}
            </Button>
            <Button type="submit" disabled={pending}>
              {pending && <Spinner data-icon="inline-start" />}
              {unconfirmed
                ? 'Reintentar'
                : confirming
                  ? 'Sí, cerrar turno'
                  : 'Continuar'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
