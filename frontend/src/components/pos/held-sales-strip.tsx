import { PencilIcon, XIcon } from 'lucide-react'
import {
  type FormEvent,
  type RefObject,
  useEffect,
  useRef,
  useState,
} from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { Knot } from '@/components/brand/kipu-svgs'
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
import { Input } from '@/components/ui/input'
import { MAX_LABEL_LENGTH, type PosCart } from '@/lib/pos-cart-store'
import { cn } from 'cn'

const TICKET =
  'flex h-9 shrink-0 items-center rounded-t-lg border border-b-0 text-sm max-sm:h-11'
const ICON =
  'inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-card hover:text-foreground focus-visible:outline-2 focus-visible:outline-monte disabled:opacity-40 max-sm:h-11 max-sm:w-11'

const nameOf = (cart: PosCart) => cart.label ?? 'Venta sin nombre'
const countOf = (cart: PosCart) =>
  cart.lines.length === 1 ? '1 producto' : `${cart.lines.length} productos`

/** The sale on screen and those set aside, as paper tickets. */
export function HeldSalesStrip({
  active,
  waiting,
  busy,
  desktop,
  returnFocus,
  onHold,
  onResume,
  onRename,
  onDiscard,
}: {
  active: PosCart | null
  waiting: PosCart[]
  /** A charge is on its way, so sales cannot be switched. */
  busy: boolean
  desktop: boolean
  returnFocus: RefObject<HTMLInputElement | null>
  onHold: () => void
  onResume: (id: string) => void
  onRename: (id: string, label: string) => void
  onDiscard: (id: string) => void
}) {
  const [renaming, setRenaming] = useState<string | null>(null)
  const [discarding, setDiscarding] = useState<PosCart | null>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const canHold = Boolean(active?.lines.length && !active.attempt && !busy)

  useEffect(() => {
    listRef.current?.scrollTo({ left: 0 })
  }, [active?.clientSaleId])

  const endRename = (label: string | null) => {
    if (renaming && label !== null) onRename(renaming, label)
    setRenaming(null)
  }
  const renameField = (cart: PosCart) => (
    <RenameField
      initial={cart.label ?? ''}
      onSave={endRename}
      onCancel={() => endRename(null)}
      returnFocus={returnFocus}
    />
  )
  const renameButton = (cart: PosCart, name: string) => (
    <button
      type="button"
      className={ICON}
      aria-label={`Cambiar nombre de ${name}`}
      onClick={() => setRenaming(cart.clientSaleId)}
    >
      <PencilIcon className="size-3.5" aria-hidden="true" />
    </button>
  )

  return (
    <div className="flex min-h-11 min-w-0 shrink-0 items-end gap-2 border-b border-border max-sm:min-h-12">
      <ul
        ref={listRef}
        aria-label="Ventas en este equipo"
        className="flex min-w-0 flex-1 items-end gap-1.5 overflow-x-auto overflow-y-hidden"
      >
        {active && (
          <li
            aria-current="true"
            className={cn(
              TICKET,
              'border-monte bg-card pl-2 font-bold text-monte',
              active.lines.length === 0 && 'pr-3',
            )}
          >
            <svg
              aria-hidden="true"
              width="16"
              height="18"
              viewBox="-7 -8 14 20"
              fill="none"
              className="mr-1.5 shrink-0"
            >
              <Knot />
            </svg>
            {renaming === active.clientSaleId ? (
              renameField(active)
            ) : (
              <>
                <span className="max-w-48 truncate">
                  {active.label ?? 'Actual'}
                </span>
                {active.lines.length > 0 &&
                  renameButton(active, active.label ?? 'la venta actual')}
              </>
            )}
          </li>
        )}
        {waiting.map((cart) => {
          const name = nameOf(cart)
          return (
            <li
              key={cart.clientSaleId}
              className={cn(TICKET, 'border-border bg-muted')}
            >
              {renaming === cart.clientSaleId ? (
                renameField(cart)
              ) : (
                <>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => onResume(cart.clientSaleId)}
                    aria-label={`Retomar ${name}, ${countOf(cart)}`}
                    className="flex h-full items-center rounded-tl-lg pr-1 pl-3 font-semibold focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-monte"
                  >
                    <span className="max-w-40 truncate max-sm:max-w-24">
                      {name}
                    </span>
                    <span className="whitespace-pre"> · {cart.lines.length}</span>
                  </button>
                  {renameButton(cart, name)}
                  <button
                    type="button"
                    className={ICON}
                    // A sale that may be charged already is never discarded.
                    disabled={busy || cart.attempt !== null}
                    title={
                      cart.attempt ? 'Tiene un cobro sin confirmar' : undefined
                    }
                    aria-label={`Descartar ${name}`}
                    onClick={() => setDiscarding(cart)}
                  >
                    <XIcon className="size-3.5" aria-hidden="true" />
                  </button>
                </>
              )}
            </li>
          )
        })}
      </ul>
      <div className="flex h-full shrink-0 items-center gap-2 pb-1">
        <Button
          variant="outline"
          className="h-9"
          disabled={!canHold}
          aria-label="Poner en espera (F8)"
          onClick={onHold}
        >
          {desktop ? '+ En espera' : '+'}
          <kbd className="ml-1.5 text-xs font-semibold text-muted-foreground">
            F8
          </kbd>
        </Button>
        {/* Room for the tap target of the "?", which would widen the page. */}
        <span className="mr-0.5 flex">
          <HelpNotePopover title="¿Qué es en espera?">
            Guarda la venta en este equipo. No aparta existencias.
          </HelpNotePopover>
        </span>
      </div>
      <AlertDialog
        open={discarding !== null}
        onOpenChange={(open) => {
          if (!open) setDiscarding(null)
        }}
      >
        {discarding && (
          <AlertDialogContent finalFocus={returnFocus}>
            <AlertDialogHeader>
              <AlertDialogTitle>
                ¿Descartar «{nameOf(discarding)}»?
              </AlertDialogTitle>
              <AlertDialogDescription>
                Tiene {countOf(discarding)}. No podrás recuperarla.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancelar</AlertDialogCancel>
              <AlertDialogAction
                variant="destructive"
                onClick={() => {
                  onDiscard(discarding.clientSaleId)
                  setDiscarding(null)
                }}
              >
                Descartar
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        )}
      </AlertDialog>
    </div>
  )
}

/** Enter or leaving the field saves; Escape cancels. */
function RenameField({
  initial,
  onSave,
  onCancel,
  returnFocus,
}: {
  initial: string
  onSave: (label: string) => void
  onCancel: () => void
  returnFocus: RefObject<HTMLInputElement | null>
}) {
  const [value, setValue] = useState(initial)
  // Unmounting after Enter or Escape may blur the field once more.
  const done = useRef(false)
  const finish = (save: boolean, refocus: boolean) => {
    if (done.current) return
    done.current = true
    if (save) onSave(value)
    else onCancel()
    if (refocus) returnFocus.current?.focus()
  }
  return (
    <form
      onSubmit={(event: FormEvent) => {
        event.preventDefault()
        finish(true, true)
      }}
    >
      <Input
        autoFocus
        aria-label="Nombre de la venta"
        placeholder="Señora del perro"
        maxLength={MAX_LABEL_LENGTH}
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onFocus={(e) => e.target.select()}
        onBlur={() => finish(true, false)}
        onKeyDown={(e) => {
          if (e.key !== 'Escape') return
          e.preventDefault()
          finish(false, true)
        }}
        className="h-8 w-44 bg-card text-sm"
      />
    </form>
  )
}
