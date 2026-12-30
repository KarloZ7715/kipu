import { type ReactNode, type RefObject, useState } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import {
  NeedsPinPill,
  type SaleDiscountProps,
  SaleDiscountRow,
} from '@/components/pos/discount-fields'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { formatCopBigInt } from '@/lib/money'
import { cashDueCents } from '@/lib/pos-cart'
import type { SaleTotals } from '@/lib/pos-math'

export function RoundingNote() {
  return (
    <HelpNotePopover title="¿Por qué cambia?">
      En efectivo se redondea a $ 50. Los pagos digitales van exactos.
    </HelpNotePopover>
  )
}

type BreakdownProps = {
  totals: SaleTotals | null
  saleDiscount: SaleDiscountProps
}

function Breakdown({ totals, saleDiscount }: BreakdownProps) {
  const hasInc = totals?.lines.some((l) => l.taxType === 'inc')
  return (
    <div className="flex flex-col gap-1.5 text-sm">
      <dl className="flex flex-col gap-1.5">
        <div className="flex justify-between gap-3">
          <dt className="text-muted-foreground">Subtotal</dt>
          <dd className="tabular-nums">
            {formatCopBigInt(
              (totals?.totalCents ?? 0n) + saleDiscount.offCents,
            )}
          </dd>
        </div>
        <div className="flex justify-between gap-3">
          <dt className="text-muted-foreground">
            {hasInc ? 'IVA e INC incluidos' : 'IVA incluido'}
          </dt>
          <dd className="tabular-nums">
            {formatCopBigInt(totals?.taxTotalCents ?? 0n)}
          </dd>
        </div>
      </dl>
      <SaleDiscountRow key={saleDiscount.saleId} {...saleDiscount} />
    </div>
  )
}

function CashLine({ total }: { total: bigint }) {
  return (
    <div className="flex items-center justify-between gap-3 text-sm">
      <span className="flex items-center gap-2 text-muted-foreground">
        En efectivo <RoundingNote />
      </span>
      <strong className="tabular-nums">
        {formatCopBigInt(cashDueCents(total))}
      </strong>
    </div>
  )
}

export function SummaryPanel({
  totals,
  saleDiscount,
  needsPin,
  register,
  cashier,
  canCharge,
  onCharge,
  header,
  footer,
}: {
  totals: SaleTotals | null
  saleDiscount: SaleDiscountProps
  /** A cashier's discount is over the limit; the PIN is asked when charging. */
  needsPin: boolean
  register: string
  cashier: string
  canCharge: boolean
  onCharge: () => void
  /** Above and below the totals, to leave the cart its full height. */
  header: ReactNode
  footer: ReactNode
}) {
  const total = totals?.totalCents ?? 0n
  return (
    <aside className="flex min-h-0 flex-col gap-3 overflow-y-auto rounded-xl border border-border bg-card p-5">
      <p className="text-sm break-words">
        <strong>{register}</strong>
        <span className="text-muted-foreground"> · {cashier}</span>
      </p>
      {header}
      <div className="mt-auto flex flex-col gap-3">
        <Breakdown totals={totals} saleDiscount={saleDiscount} />
        {needsPin && <NeedsPinPill />}
        <div className="border-t border-border pt-3">
          <p className="text-xs font-bold tracking-wider text-muted-foreground uppercase">
            Total
          </p>
          <p className="text-[40px] leading-[48px] font-extrabold break-all tabular-nums">
            {formatCopBigInt(total)}
          </p>
        </div>
        <CashLine total={total} />
        <Button
          className="h-16 text-xl font-extrabold"
          disabled={!canCharge}
          onClick={onCharge}
        >
          Cobrar <kbd className="ml-2 text-sm font-semibold opacity-80">F4</kbd>
        </Button>
      </div>
      {footer}
    </aside>
  )
}

/** Pinned above the bottom navigation on narrow screens. */
export function PayBar({
  totals,
  saleDiscount,
  needsPin,
  canCharge,
  onCharge,
  returnFocus,
}: {
  totals: SaleTotals | null
  saleDiscount: SaleDiscountProps
  needsPin: boolean
  canCharge: boolean
  onCharge: () => void
  returnFocus: RefObject<HTMLInputElement | null>
}) {
  const [open, setOpen] = useState(false)
  const total = totals?.totalCents ?? 0n
  return (
    <>
      <div className="fixed inset-x-0 bottom-(--bottom-nav) z-20 flex h-16 items-center justify-between gap-3 border-t border-border bg-card px-3">
        <button
          type="button"
          aria-haspopup="dialog"
          onClick={() => setOpen(true)}
          className="flex min-h-11 min-w-0 flex-col justify-center text-left"
        >
          <span className="truncate text-xl font-extrabold tabular-nums">
            {formatCopBigInt(total)}
          </span>
          {needsPin ? (
            <span className="truncate rounded-sm bg-paper-note px-1 text-xs font-bold text-maiz-ink">
              Necesita PIN de supervisor
            </span>
          ) : (
            <span className="truncate text-xs text-muted-foreground">
              Efectivo {formatCopBigInt(cashDueCents(total))} · Ver detalle ▴
            </span>
          )}
        </button>
        <Button
          className="h-12 shrink-0 px-6 text-base font-extrabold"
          disabled={!canCharge}
          onClick={onCharge}
        >
          Cobrar
        </Button>
      </div>
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent
          side="bottom"
          finalFocus={returnFocus}
          className="max-h-[85dvh] overflow-y-auto rounded-t-xl pb-[env(safe-area-inset-bottom)]"
        >
          <SheetHeader>
            <SheetTitle>Detalle de la venta</SheetTitle>
          </SheetHeader>
          <div className="flex flex-col gap-3 px-4 pb-4">
            <Breakdown totals={totals} saleDiscount={saleDiscount} />
            {needsPin && <NeedsPinPill />}
            <div className="flex justify-between border-t border-border pt-3 text-lg font-extrabold">
              <span>Total</span>
              <span className="tabular-nums">{formatCopBigInt(total)}</span>
            </div>
            <CashLine total={total} />
          </div>
        </SheetContent>
      </Sheet>
    </>
  )
}
