import { MinusIcon, PlusIcon } from 'lucide-react'
import { type ComponentProps, useRef } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatCop, getBaseUnitShortLabel } from '@/lib/money'
import type { CatalogItem } from '@/lib/pos-catalog-db'
import type { LineAction } from '@/lib/pos-checkout'
import { isBulk, lineName, type PricedLine } from '@/lib/pos-cart'

export function PresentationSelect({
  priced,
  siblings,
  disabled,
  onChange,
}: {
  priced: PricedLine
  siblings: CatalogItem[]
  disabled: boolean
  onChange: (item: CatalogItem) => void
}) {
  const { item, line } = priced
  // A withdrawn presentation can still be swapped for one on sale.
  const options = item ? siblings : siblings.filter((s) => s.sellable)
  if (options.length < (item ? 2 : 1)) {
    return (
      <span className="text-xs text-muted-foreground">
        {item?.presentation_name ?? line.presentationName}
      </span>
    )
  }
  return (
    <select
      aria-label={`Presentación de ${lineName(priced)}`}
      value={item?.presentation_id ?? ''}
      disabled={disabled}
      onChange={(e) => {
        const next = options.find((s) => s.presentation_id === e.target.value)
        if (next) onChange(next)
      }}
      className="h-7 max-w-full rounded-md border border-border bg-card px-1.5 text-xs focus-visible:outline-2 focus-visible:outline-monte max-lg:h-11 max-lg:min-w-11 max-lg:text-sm"
    >
      {!item && (
        <option value="" disabled>
          {line.presentationName ?? 'Elige otra presentación'} (ya no está)
        </option>
      )}
      {options.map((s) => (
        <option key={s.presentation_id} value={s.presentation_id}>
          {s.presentation_name}
        </option>
      ))}
    </select>
  )
}

export function QuantityStepper({
  priced,
  disabled,
  onChange,
  onStep,
  onDone,
  ...input
}: {
  priced: PricedLine
  disabled: boolean
  onChange: (raw: string) => void
  onStep: (step: 1 | -1) => void
  /** Enter in the field. */
  onDone: () => void
} & Omit<ComponentProps<typeof Input>, 'onChange'>) {
  const focusedAt = useRef(0)
  const { item, line } = priced
  const unit = item && isBulk(item) ? getBaseUnitShortLabel(item.base_unit) : ''
  return (
    <div className="flex items-center gap-1">
      <Button
        type="button"
        variant="outline"
        size="icon-lg"
        className="max-lg:size-11"
        aria-label="Una menos"
        disabled={disabled}
        onClick={() => onStep(-1)}
      >
        <MinusIcon />
      </Button>
      <Input
        {...input}
        data-qty={line.key}
        inputMode="decimal"
        autoComplete="off"
        maxLength={15}
        aria-label={`Cantidad de ${lineName(priced)}${unit && ` en ${unit}`}`}
        value={line.quantityRaw}
        placeholder={unit || '0'}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        onFocus={(e) => {
          focusedAt.current = performance.now()
          e.currentTarget.select()
        }}
        onKeyDown={(e) => {
          if (e.key !== 'Enter') return
          e.preventDefault()
          // Not the second Enter of the scan that opened the field.
          if (!e.repeat && performance.now() - focusedAt.current > 300) onDone()
        }}
        className="h-9 w-20 bg-card text-center tabular-nums max-lg:h-11"
      />
      <Button
        type="button"
        variant="outline"
        size="icon-lg"
        className="max-lg:size-11"
        aria-label="Una más"
        disabled={disabled}
        onClick={() => onStep(1)}
      >
        <PlusIcon />
      </Button>
    </div>
  )
}

function actionLabel(action: LineAction): string {
  switch (action.type) {
    case 'write_off':
      return 'Dar de baja'
    case 'remove':
      return 'Quitar del carrito'
    case 'keep':
      return `Dejar ${action.quantityRaw}`
    case 'auto_lot':
      return 'Usar lote auto'
  }
}

/** What is wrong with a line, or what changed since it was added. */
export function LineNotes({
  priced,
  serverError,
  disabled,
  onAction,
}: {
  priced: PricedLine
  serverError: { message: string; actions: LineAction[] } | null
  disabled: boolean
  onAction: (action: LineAction) => void
}) {
  const { item, line } = priced
  const error = serverError?.message ?? priced.error
  return (
    <>
      {error && (
        <p role="alert" className="text-xs font-semibold text-destructive">
          {error}
        </p>
      )}
      {serverError && serverError.actions.length > 0 && (
        <div className="flex flex-wrap gap-2 py-1">
          {serverError.actions.map((action) => (
            <Button
              key={action.type}
              type="button"
              variant="outline"
              className="h-8 max-lg:h-11"
              disabled={disabled}
              onClick={(e) => {
                e.stopPropagation()
                onAction(action)
              }}
            >
              {actionLabel(action)}
            </Button>
          ))}
        </div>
      )}
      {item && item.sale_price_cents !== line.seenPriceCents && (
        <p className="text-xs font-medium text-maiz-ink">
          Cambió el precio: antes {formatCop(line.seenPriceCents)}
        </p>
      )}
    </>
  )
}
