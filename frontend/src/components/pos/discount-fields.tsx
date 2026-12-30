import { cn } from 'cn'
import { type KeyboardEvent, useState } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { formatCopBigInt } from '@/lib/money'
import { lineName, type PricedLine } from '@/lib/pos-cart'
import type { PosDiscount } from '@/lib/pos-cart-store'
import { discountLabel } from '@/lib/pos-discount'

const KINDS = [
  { kind: 'percent', symbol: '%', label: 'Porcentaje' },
  { kind: 'fixed', symbol: '$', label: 'Valor en pesos' },
] as const

/** A percentage or an amount off, kept as typed. */
function DiscountInput({
  discount,
  disabled,
  error,
  autoFocus,
  onChange,
  onDone,
}: {
  autoFocus?: boolean
  discount: PosDiscount | null
  disabled: boolean
  error: string | null
  onChange: (discount: PosDiscount) => void
  onDone: () => void
}) {
  const kind = discount?.kind ?? 'percent'
  return (
    <div className="flex items-center gap-1">
      {KINDS.map((option) => (
        <Button
          key={option.kind}
          type="button"
          variant="outline"
          aria-label={option.label}
          aria-pressed={kind === option.kind}
          disabled={disabled}
          onClick={() => {
            // "10" % is not "$ 10": what was typed does not carry over.
            if (kind !== option.kind) onChange({ kind: option.kind, raw: '' })
          }}
          className={cn(
            'size-11 lg:size-9',
            kind === option.kind && 'border-monte bg-monte-tint text-monte',
          )}
        >
          {option.symbol}
        </Button>
      ))}
      <Input
        autoFocus={autoFocus}
        inputMode="decimal"
        autoComplete="off"
        maxLength={15}
        aria-label={
          kind === 'percent' ? 'Descuento en porcentaje' : 'Descuento en pesos'
        }
        aria-invalid={error ? true : undefined}
        value={discount?.raw ?? ''}
        placeholder="0"
        disabled={disabled}
        onChange={(e) => onChange({ kind, raw: e.target.value })}
        onKeyDown={(e: KeyboardEvent) => {
          if (e.key !== 'Enter') return
          e.preventDefault()
          if (!e.repeat) onDone()
        }}
        className="h-11 min-w-0 flex-1 bg-card tabular-nums lg:h-9"
      />
    </div>
  )
}

/** One line's discount, with what the line ends up costing. */
export function LineDiscountFields({
  priced,
  disabled,
  cashier,
  onChange,
  onDone,
}: {
  priced: PricedLine
  disabled: boolean
  cashier: boolean
  onChange: (discount: PosDiscount | null) => void
  onDone: () => void
}) {
  return (
    <div className="flex w-full flex-col gap-1.5">
      <p className="flex items-center gap-2 text-sm font-semibold">
        Descuento
        {cashier && (
          <HelpNotePopover title="¿Cuánto puedo rebajar?">
            Tu tope se revisa en cada producto. Si lo pasas, pide el PIN.
          </HelpNotePopover>
        )}
      </p>
      <DiscountInput
        discount={priced.line.discount}
        disabled={disabled}
        error={priced.error}
        onChange={onChange}
        onDone={onDone}
      />
      <p className="text-sm text-muted-foreground" aria-live="polite">
        Total de la línea:{' '}
        <strong className="text-foreground tabular-nums">
          {priced.totals
            ? formatCopBigInt(priced.totals.lineTotalCents)
            : '—'}
        </strong>
      </p>
      {priced.line.discount?.raw && (
        <Button
          type="button"
          variant="ghost"
          className="h-9 self-start"
          disabled={disabled}
          onClick={() => onChange(null)}
        >
          Quitar descuento
        </Button>
      )}
    </div>
  )
}

/** The discount editor of a cart row on wide screens. */
export function LineDiscountPopover(props: {
  priced: PricedLine
  disabled: boolean
  cashier: boolean
  onChange: (discount: PosDiscount | null) => void
}) {
  const [open, setOpen] = useState(false)
  const { priced, disabled } = props
  const label = discountLabel(priced.line.discount)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        disabled={disabled}
        aria-label={`Descuento de ${lineName(priced)}${label ? `: ${label}` : ''}`}
        className={cn(
          'h-7 rounded-full border px-2.5 text-xs font-semibold focus-visible:outline-2 focus-visible:outline-monte disabled:opacity-50',
          label
            ? 'border-monte bg-monte-tint text-monte'
            : 'border-border text-muted-foreground hover:text-foreground',
        )}
      >
        {label ?? 'Descuento'}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-3">
        <p className="truncate font-bold">{lineName(priced)}</p>
        <LineDiscountFields {...props} onDone={() => setOpen(false)} />
        {priced.error && (
          <p role="alert" className="text-xs font-semibold text-destructive">
            {priced.error}
          </p>
        )}
        <Button type="button" className="h-9" onClick={() => setOpen(false)}>
          Listo
        </Button>
      </PopoverContent>
    </Popover>
  )
}

export type SaleDiscountProps = {
  /** Closes the editor when another sale comes on screen. */
  saleId: string
  discount: PosDiscount | null
  /** What it takes off the total. */
  offCents: bigint
  /** True when offCents includes tax because prices exclude IVA. */
  includesTax?: boolean
  error: string | null
  disabled: boolean
  onChange: (discount: PosDiscount | null) => void
}

/** The discount on the whole sale, within the totals. */
export function SaleDiscountRow({
  discount,
  offCents,
  includesTax,
  error,
  disabled,
  onChange,
}: SaleDiscountProps) {
  const [open, setOpen] = useState(false)
  const set = Boolean(discount?.raw.trim())
  return (
    <div className="flex flex-col gap-2 text-sm">
      <div className="flex items-center justify-between gap-3">
        <span className="flex items-center gap-2 text-muted-foreground">
          {includesTax ? 'Descuento venta (con IVA)' : 'Descuento venta'}
          <Button
            type="button"
            variant="outline"
            aria-expanded={open}
            aria-label={
              set ? 'Editar descuento de la venta' : 'Agregar descuento a la venta'
            }
            className="h-7 rounded-full px-2.5 text-xs text-monte max-lg:h-11"
            disabled={disabled}
            onClick={() => setOpen((value) => !value)}
          >
            {set ? 'Editar' : '+'}
          </Button>
        </span>
        {offCents > 0n && (
          <span className="font-semibold text-monte tabular-nums">
            −{formatCopBigInt(offCents)}
          </span>
        )}
      </div>
      {open && (
        <div className="flex flex-col gap-1.5">
          <DiscountInput
            autoFocus
            discount={discount}
            disabled={disabled}
            error={error}
            onChange={onChange}
            onDone={() => setOpen(false)}
          />
          {set && (
            <Button
              type="button"
              variant="ghost"
              className="h-9 self-start"
              disabled={disabled}
              onClick={() => {
                onChange(null)
                setOpen(false)
              }}
            >
              Quitar descuento
            </Button>
          )}
        </div>
      )}
      {error && (
        <p role="alert" className="text-xs font-semibold text-destructive">
          {error}
        </p>
      )}
    </div>
  )
}

export function NeedsPinPill() {
  return (
    <p className="rounded-md bg-paper-note px-3 py-1.5 text-center text-xs font-bold text-maiz-ink">
      Necesita PIN de supervisor
    </p>
  )
}
