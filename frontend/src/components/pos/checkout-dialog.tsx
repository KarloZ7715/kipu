import {
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import { RoundingNote } from '@/components/pos/totals'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { parseCashInput } from '@/lib/cash'
import { formatCopBigInt } from '@/lib/money'
import type { CatalogItem } from '@/lib/pos-catalog-db'
import { cashDueCents } from '@/lib/pos-cart'
import { billSuggestions, totalChangedMessage } from '@/lib/pos-checkout'

/** Keys typed this soon after opening, scanning, or a new warning were not meant for here. */
const GUARD_MS = 300

/** Cash checkout. Mount it only while open. */
export function CheckoutDialog({
  totalCents,
  canCharge,
  sending,
  message,
  notice,
  scanned,
  lastScanAt,
  returnFocus,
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
  onAddScanned: () => void
  onLeaveScanned: () => void
  onConfirm: (tenderedCents: bigint) => void
  onClose: () => void
}) {
  const [received, setReceived] = useState('')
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
  const due = cashDueCents(totalCents)
  const parsed = received.trim() ? parseCashInput(received).cents : null
  const invalid = received.trim() !== '' && parsed === null
  // Empty means the customer pays exactly.
  const tendered = received.trim() ? BigInt(parsed ?? 0) : due
  const missing = due - tendered
  const ready =
    canCharge &&
    !sending &&
    !invalid &&
    missing <= 0n &&
    scanned.length === 0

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
        initialFocus={inputRef}
        finalFocus={returnFocus}
        onKeyDownCapture={guardEnter}
        className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-md max-md:flex max-md:scroll-pb-24 max-md:flex-col max-md:top-0 max-md:left-0 max-md:h-dvh max-md:max-h-dvh max-md:max-w-full max-md:translate-x-0 max-md:translate-y-0 max-md:rounded-none"
      >
        <DialogHeader>
          <DialogTitle>Cobrar en efectivo</DialogTitle>
          <DialogDescription className="sr-only">
            Escribe cuánto recibes, o confirma si es exacto.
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
          onSubmit={(e) => {
            e.preventDefault()
            if (!ready) return
            setMoved(null)
            onConfirm(due === 0n ? 0n : tendered)
          }}
        >
          <dl className="flex flex-col gap-1">
            <div className="flex justify-between">
              <dt>Total</dt>
              <dd className="font-bold tabular-nums">
                {formatCopBigInt(totalCents)}
              </dd>
            </div>
            <div className="flex justify-between">
              <dt className="flex items-center gap-2">
                En efectivo <RoundingNote />
              </dt>
              <dd className="text-lg font-extrabold tabular-nums">
                {formatCopBigInt(due)}
              </dd>
            </div>
          </dl>
          <label className="flex flex-col gap-1.5 text-sm font-semibold">
            Recibido
            <Input
              ref={inputRef}
              inputMode="decimal"
              autoComplete="off"
              maxLength={20}
              value={received}
              placeholder={formatCopBigInt(due)}
              aria-invalid={invalid || undefined}
              onChange={(e) => setReceived(e.target.value)}
              className="h-12 bg-card text-xl tabular-nums"
            />
          </label>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              className="h-11"
              onClick={() => {
                setReceived('')
                inputRef.current?.focus()
              }}
            >
              Exacto
            </Button>
            {billSuggestions(due).map((bill) => (
              <Button
                key={String(bill)}
                type="button"
                variant="outline"
                className="h-11 tabular-nums"
                onClick={() => {
                  setReceived(formatCopBigInt(bill).replace('$ ', ''))
                  inputRef.current?.focus()
                }}
              >
                {formatCopBigInt(bill)}
              </Button>
            ))}
          </div>
          <div aria-live="polite" className="rounded-lg bg-monte-tint p-3">
            {invalid ? (
              <p className="font-semibold text-destructive">
                Escribe un monto válido.
              </p>
            ) : missing > 0n ? (
              <p className="text-2xl font-extrabold text-destructive tabular-nums">
                Faltan {formatCopBigInt(missing)}
              </p>
            ) : (
              <>
                <p className="text-xs font-bold tracking-wider uppercase">
                  Vueltas
                </p>
                <p className="text-4xl font-extrabold break-all tabular-nums">
                  {formatCopBigInt(-missing)}
                </p>
              </>
            )}
          </div>
          {/* Stays in reach when a keyboard or a banner shortens the screen. */}
          <div className="flex gap-2 max-md:sticky max-md:-bottom-4 max-md:-mx-4 max-md:mt-auto max-md:-mb-4 max-md:border-t max-md:border-border max-md:bg-popover max-md:p-4">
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
