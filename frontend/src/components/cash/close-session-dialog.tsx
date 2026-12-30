import { useOnError } from '@refinedev/core'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { HeldSalesWarning } from '@/components/cash/held-sales-warning'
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
import {
  CASH_OVER_LIMIT,
  describeOpening,
  parseCashInput,
} from '@/lib/cash'
import { formatCop } from '@/lib/money'
import { countHeldSales } from '@/lib/pos-cart-store'
import { isUnconfirmed } from '@/lib/write-errors'
import {
  type CashClosing,
  cashErrorMessage,
  closeCashSession,
} from '@/providers/cash-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'

// "Continuar" and the final button are in the same place, so a double click must
// not confirm a count that nobody can change.
const DOUBLE_CLICK_MS = 600

/**
 * Closes a session with a blind count: it never shows how much was expected.
 * Mount it only while open.
 */
export function CloseSessionDialog({
  tenantId,
  sessionId,
  registerName,
  openedByName,
  openedAt,
  canSeeReport,
  finalFocus,
  onClose,
  onClosed,
}: {
  tenantId: string
  sessionId: string
  registerName: string
  openedByName: string
  openedAt: string
  canSeeReport: boolean
  finalFocus: () => HTMLElement | null
  onClose: () => void
  /** The session is closed now. The dialog stays open to say so. */
  onClosed: () => void
}) {
  const { mutate: checkError } = useOnError()
  const navigate = useNavigate()
  const [heldSales, setHeldSales] = useState(() => countHeldSales(tenantId))
  const [counted, setCounted] = useState('')
  const [note, setNote] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [pending, setPending] = useState(false)
  const [unconfirmed, setUnconfirmed] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [closing, setClosing] = useState<CashClosing | null>(null)
  const [alreadyClosed, setAlreadyClosed] = useState(false)
  const countedRef = useRef<HTMLInputElement>(null)
  const amountRef = useRef<HTMLParagraphElement>(null)
  const doneRef = useRef<HTMLHeadingElement>(null)
  const confirmingSince = useRef(0)

  const { cents, overLimit } = parseCashInput(counted)
  const locked = pending || unconfirmed

  // Each step replaces what had the focus. Counting has its own autoFocus.
  useEffect(() => {
    const step = closing || alreadyClosed ? doneRef : amountRef
    step.current?.focus()
  }, [confirming, closing, alreadyClosed])

  const close = async (amount: number) => {
    setPending(true)
    try {
      setClosing(await closeCashSession(sessionId, amount, note.trim()))
      onClosed()
    } catch (err) {
      checkError(err)
      // Only a session closed with another count answers this way.
      if (getCatalogErrorStatus(err) === 409) {
        setAlreadyClosed(true)
        onClosed()
        return
      }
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

  if (alreadyClosed) {
    return (
      <Dialog
        open
        disablePointerDismissal
        onOpenChange={(open) => {
          if (!open) onClose()
        }}
      >
        <DialogContent
          finalFocus={finalFocus}
          showCloseButton={false}
          className="sm:max-w-lg"
        >
          <DialogHeader>
            <DialogTitle ref={doneRef} tabIndex={-1} className="outline-none">
              Este turno ya se cerró.
            </DialogTitle>
            <DialogDescription>
              No guardamos el conteo que acabas de escribir.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button onClick={onClose}>Cerrar</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    )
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
        <DialogContent
          finalFocus={finalFocus}
          className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg"
        >
          <DialogHeader>
            <DialogTitle ref={doneRef} tabIndex={-1} className="outline-none">
              Turno cerrado
            </DialogTitle>
            <DialogDescription>
              Contaste {formatCop(closing.counted_cash_cents ?? 0)} en{' '}
              {closing.register_name}.
            </DialogDescription>
          </DialogHeader>
          {!canSeeReport && (
            <p>El propietario o un administrador revisará el resultado.</p>
          )}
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
          {closing.refunds.length > 0 && (
            <section aria-labelledby="closing-refunds">
              <h3 id="closing-refunds" className="mb-3 text-sm font-bold">
                Devoluciones que no fueron en efectivo
              </h3>
              <PaymentTotals
                totals={closing.refunds}
                noun={['devolución', 'devoluciones']}
              />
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
            <DialogTitle>
              {confirming ? `¿Cerrar ${registerName}?` : `Cerrar ${registerName}`}
            </DialogTitle>
            <DialogDescription>
              {confirming
                ? `${describeOpening(openedByName, openedAt)} Después no podrás cambiar el conteo ni vender en este turno.`
                : 'Cuenta todo el efectivo de la caja, incluida la base.'}
            </DialogDescription>
          </DialogHeader>

          {confirming && cents !== null ? (
            <>
              <p
                ref={amountRef}
                tabIndex={-1}
                className="rounded-xl border border-border bg-card px-4 py-5 text-center text-2xl font-extrabold tabular-nums focus-visible:outline-2 focus-visible:outline-monte"
              >
                {formatCop(cents)}
              </p>
              {cents === 0 && (
                <PaperNote>
                  Vas a cerrar el turno con $ 0 contados. Esta acción no se
                  puede deshacer.
                </PaperNote>
              )}
            </>
          ) : (
            <>
              <HeldSalesWarning
                count={heldSales}
                onReview={() => {
                  onClose()
                  void navigate('/vender')
                }}
                onContinue={() => {
                  setHeldSales(0)
                  countedRef.current?.focus()
                }}
              />
              <MoneyField
                label="Efectivo contado"
                ref={countedRef}
                value={counted}
                autoFocus
                onChange={setCounted}
                note={
                  <HelpNotePopover title="¿Por qué es ciego?">
                    Cuenta billetes y monedas sin ver el esperado. El dueño o
                    admin revisará el cuadre.
                  </HelpNotePopover>
                }
                error={
                  !submitted || cents !== null
                    ? undefined
                    : overLimit
                      ? CASH_OVER_LIMIT
                      : 'Escribe cuánto contaste, o 0 si no hay nada.'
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
            <Button
              type="submit"
              disabled={pending}
              focusableWhenDisabled
              className="aria-disabled:opacity-50"
            >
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
