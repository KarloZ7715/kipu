import {
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import { flushSync } from 'react-dom'
import { SupervisorApprovalFields } from '@/components/inventory/supervisor-approval-fields'
import { BuyerFields } from '@/components/pos/buyer-fields'
import { PaymentFields } from '@/components/pos/payment-fields'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/spinner'
import {
  type Approval,
  approvalErrors,
  EMPTY_APPROVAL,
} from '@/lib/approval'
import { formatDecimalInput, formatCopBigInt } from '@/lib/money'
import {
  type Buyer,
  type BuyerDraft,
  EMPTY_BUYER,
  readBuyer,
} from '@/lib/pos-buyer'
import type { CatalogItem } from '@/lib/pos-catalog-db'
import { type SaleApproval, totalChangedMessage } from '@/lib/pos-checkout'
import type { SalePayload } from '@/lib/pos-cart-store'
import {
  INITIAL_PAYMENT,
  type PaymentDraft,
  planPayment,
} from '@/lib/pos-payments'
import type { Role } from '@/lib/roles'

/** Keys typed this soon after opening, scanning, or a new warning were not meant for here. */
const GUARD_MS = 300

export type Confirmation = {
  payments: SalePayload['payments']
  buyer: Buyer | undefined
  approval: SaleApproval | undefined
}

/** Checkout. Mount it only while open. */
export function CheckoutDialog({
  totalCents,
  canCharge,
  sending,
  message,
  notice,
  scanned,
  lastScanAt,
  returnFocus,
  role,
  needsApproval,
  limitPercent,
  pinError,
  onAddScanned,
  onLeaveScanned,
  onConfirm,
  onClose,
}: {
  totalCents: bigint
  canCharge: boolean
  sending: boolean
  /** Why the last confirmation was not accepted. */
  message: string | null
  /** A problem with a scan made while this was open. */
  notice: ReactNode
  /** Scanned while this was open, and not part of the charge yet. */
  scanned: CatalogItem[]
  lastScanAt: RefObject<number>
  returnFocus: RefObject<HTMLInputElement | null>
  role: Role
  /** A supervisor has to approve the discount with their PIN. */
  needsApproval: boolean
  /** The cashier's discount limit, or null when it could not be read. */
  limitPercent: string | null
  /** A new object each time the server refuses the PIN. */
  pinError: { message: string } | null
  onAddScanned: () => void
  onLeaveScanned: () => void
  onConfirm: (confirmation: Confirmation) => void
  onClose: () => void
}) {
  const [draft, setDraft] = useState<PaymentDraft>(INITIAL_PAYMENT)
  const [buyer, setBuyer] = useState<BuyerDraft | null>(null)
  const [approval, setApproval] = useState<Approval>(EMPTY_APPROVAL)
  /** Field errors show once confirming was tried. */
  const [tried, setTried] = useState(false)
  const submitRef = useRef<HTMLButtonElement>(null)
  const pinRef = useRef<HTMLInputElement>(null)
  const buyerRef = useRef<HTMLFieldSetElement>(null)
  const approvalRef = useRef<HTMLDivElement>(null)
  // A refused PIN is typed again; everything else stays.
  const [seenPinError, setSeenPinError] = useState(pinError)
  if (seenPinError !== pinError) {
    setSeenPinError(pinError)
    if (pinError) setApproval((current) => ({ ...current, pin: '' }))
  }
  const [seenApproval, setSeenApproval] = useState(needsApproval)
  if (seenApproval !== needsApproval) {
    setSeenApproval(needsApproval)
    if (needsApproval) setTried(false)
  }
  useEffect(() => {
    if (pinError) pinRef.current?.focus()
  }, [pinError])
  const [openedAt] = useState(() => performance.now())
  const inputRef = useRef<HTMLInputElement>(null)
  // Warns when the total moves by itself, as after a catalog sync.
  const [recalculations, setRecalculations] = useState(0)
  const [seen, setSeen] = useState({ totalCents, recalculations })
  const [moved, setMoved] = useState<string | null>(null)
  if (
    seen.totalCents !== totalCents ||
    seen.recalculations !== recalculations
  ) {
    setSeen({ totalCents, recalculations })
    setMoved(
      seen.recalculations === recalculations
        ? totalChangedMessage(seen.totalCents, totalCents)
        : null,
    )
  }
  // The newer of the two says what is on screen.
  const warning = moved ?? message
  const warnedAt = useRef(0)
  useLayoutEffect(() => {
    if (warning) warnedAt.current = performance.now()
  }, [warning])
  const plan = planPayment(totalCents, draft)
  const read = buyer ? readBuyer(buyer) : null
  const invalidApproval = approvalErrors(approval)
  const ready =
    canCharge && !sending && plan.payments !== null && scanned.length === 0

  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!ready || !plan.payments) return
    flushSync(() => setTried(true))
    if (read && Object.keys(read.errors).length) {
      ;(
        buyerRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]') ??
        buyerRef.current?.querySelector<HTMLInputElement>('input')
      )?.focus()
      return
    }
    if (needsApproval) {
      if (!approval.userId) {
        approvalRef.current?.querySelector<HTMLElement>('button')?.focus()
        return
      }
      if (invalidApproval.pin) {
        pinRef.current?.focus()
        return
      }
    }
    setMoved(null)
    onConfirm({
      payments: plan.payments,
      buyer: read?.buyer,
      approval: needsApproval
        ? { user_id: approval.userId, pin: approval.pin }
        : undefined,
    })
  }

  const guardEnter = (event: KeyboardEvent) => {
    if (event.key !== 'Enter') return
    const now = performance.now()
    if (
      event.repeat ||
      now - openedAt < GUARD_MS ||
      now - warnedAt.current < GUARD_MS ||
      now - lastScanAt.current < GUARD_MS
    ) {
      event.preventDefault()
      event.stopPropagation()
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !sending) onClose()
      }}
    >
      <DialogContent
        initialFocus={() => inputRef.current ?? submitRef.current}
        finalFocus={returnFocus}
        onKeyDownCapture={guardEnter}
        className="max-h-[calc(100dvh-2rem)] scroll-pb-24 overflow-y-auto sm:max-w-md max-md:flex max-md:flex-col max-md:top-0 max-md:left-0 max-md:h-dvh max-md:max-h-dvh max-md:max-w-full max-md:translate-x-0 max-md:translate-y-0 max-md:rounded-none"
      >
        <DialogHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-2 pr-8">
            <DialogTitle>Cobrar</DialogTitle>
            <p className="font-extrabold tabular-nums">
              Total {formatCopBigInt(totalCents)}
            </p>
          </div>
          <DialogDescription className="sr-only">
            Elige cómo paga y confirma el cobro.
          </DialogDescription>
        </DialogHeader>
        {scanned.length > 0 && (
          <div
            role="alert"
            className="flex flex-col gap-2 rounded-lg border border-maiz bg-paper-note p-3"
          >
            <p className="font-semibold">
              Escaneaste{' '}
              {scanned
                .map((s) => `${s.product_name} (${s.presentation_name})`)
                .join(', ')}
              . No está en este cobro.
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                className="h-11"
                onClick={() => {
                  setRecalculations((n) => n + 1)
                  onAddScanned()
                  inputRef.current?.focus()
                }}
              >
                Agregar y recalcular
              </Button>
              <Button
                type="button"
                variant="outline"
                className="h-11"
                onClick={() => {
                  onLeaveScanned()
                  inputRef.current?.focus()
                }}
              >
                Dejar para la próxima
              </Button>
            </div>
          </div>
        )}
        {[warning, notice].map(
          (text, i) =>
            text && (
              <p
                key={i}
                role="alert"
                className="font-semibold text-destructive"
              >
                {text}
              </p>
            ),
        )}
        <form
          noValidate
          className="flex flex-col gap-4 max-md:shrink-0 max-md:grow"
          onSubmit={submit}
        >
          <PaymentFields
            totalCents={totalCents}
            draft={draft}
            plan={plan}
            inputRef={inputRef}
            onChange={setDraft}
          />
          {needsApproval && (
            <div
              ref={approvalRef}
              className="flex flex-col gap-3 rounded-lg bg-paper-note p-3"
            >
              <p className="text-sm font-semibold text-maiz-ink">
                Descuento supera tu tope
                {limitPercent !== null &&
                  ` (${formatDecimalInput(limitPercent)} %)`}
                . Pide el PIN de un supervisor.
              </p>
              <SupervisorApprovalFields
                role={role}
                value={approval}
                onChange={setApproval}
                pinRef={pinRef}
                errors={{
                  userId: tried ? invalidApproval.userId : undefined,
                  pin:
                    pinError && !approval.pin
                      ? pinError.message
                      : tried
                        ? invalidApproval.pin
                        : undefined,
                }}
              />
            </div>
          )}
          {buyer ? (
            <BuyerFields
              value={buyer}
              errors={tried && read ? read.errors : {}}
              containerRef={buyerRef}
              onChange={setBuyer}
              onRemove={() => setBuyer(null)}
            />
          ) : (
            <p className="text-sm text-muted-foreground">
              Consumidor final ·{' '}
              <button
                type="button"
                aria-label="Cambiar comprador"
                className="min-h-11 font-semibold text-monte underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-monte"
                onClick={() => setBuyer(EMPTY_BUYER)}
              >
                Cambiar
              </button>
            </p>
          )}
          {/* Stays in reach when a keyboard, PIN fields, or a banner shortens the screen. */}
          <div className="sticky -bottom-4 -mx-4 mt-auto -mb-4 flex gap-2 border-t border-border bg-popover p-4">
            <Button
              type="button"
              variant="outline"
              className="h-12 flex-1"
              disabled={sending}
              onClick={onClose}
            >
              Cancelar <kbd className="ml-1 text-xs opacity-70">Esc</kbd>
            </Button>
            <Button
              ref={submitRef}
              type="submit"
              className="h-12 flex-[2] font-bold"
              disabled={!ready}
            >
              {sending && <Spinner data-icon="inline-start" />}
              Confirmar cobro <kbd className="ml-1 text-xs opacity-70">↵</kbd>
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
