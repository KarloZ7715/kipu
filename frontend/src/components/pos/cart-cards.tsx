import { cn } from 'cn'
import type { RefObject } from 'react'
import { LineDiscountFields } from '@/components/pos/discount-fields'
import {
  LineNotes,
  PresentationSelect,
  QuantityStepper,
} from '@/components/pos/line-controls'
import type { CartViewProps } from '@/components/pos/cart-table'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { formatCopBigInt } from '@/lib/money'
import { lineName } from '@/lib/pos-cart'
import { discountLabel } from '@/lib/pos-discount'

/** The cart on narrow screens; a tap edits a line in a bottom sheet. */
export function CartCards({
  editingKey,
  onEdit,
  returnFocus,
  ...props
}: CartViewProps & {
  editingKey: string | null
  onEdit: (key: string | null) => void
  returnFocus: RefObject<HTMLInputElement | null>
}) {
  const { lines, disabled, flashKey, lineError } = props
  const editing = lines.find((p) => p.line.key === editingKey)
  const errorFor = (key: string) =>
    lineError?.key === key ? lineError : null

  return (
    <>
      <ul className="flex flex-col gap-2">
        {lines.map((priced) => {
          const { line, item, totals } = priced
          return (
            <li key={line.key} data-row={line.key}>
              <button
                type="button"
                onClick={() => onEdit(line.key)}
                className={cn(
                  'flex min-h-18 w-full items-center justify-between gap-3 rounded-xl border border-border bg-card px-3 py-2 text-left',
                  line.key === flashKey && 'bg-monte-tint',
                )}
              >
                <span className="min-w-0">
                  <span className="block truncate text-sm font-semibold">
                    {lineName(priced)}
                  </span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {line.quantityRaw || '—'} ×{' '}
                    {item?.presentation_name ?? line.presentationName}
                    {discountLabel(line.discount) &&
                      ` · ${discountLabel(line.discount)}`}
                  </span>
                  <LineNotes priced={priced} serverError={errorFor(line.key)} />
                </span>
                <span className="shrink-0 font-bold tabular-nums">
                  {totals ? formatCopBigInt(totals.lineTotalCents) : '—'}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
      <Sheet
        open={Boolean(editing)}
        onOpenChange={(open) => {
          if (!open) onEdit(null)
        }}
      >
        {editing && (
          <SheetContent
            side="bottom"
            finalFocus={returnFocus}
            initialFocus={() =>
              document.querySelector<HTMLInputElement>(
                `[data-slot="sheet-content"] [data-qty]`,
              )
            }
            className="max-h-[85dvh] overflow-y-auto rounded-t-xl pb-[env(safe-area-inset-bottom)]"
          >
            <SheetHeader className="pr-12">
              <SheetTitle>{lineName(editing)}</SheetTitle>
            </SheetHeader>
            <div className="flex flex-col items-start gap-3 px-4 pb-4">
              <PresentationSelect
                priced={editing}
                siblings={props.siblingsOf(editing.line.productId)}
                disabled={disabled}
                onChange={(next) =>
                  props.onPresentation(editing.line.key, next)
                }
              />
              <QuantityStepper
                priced={editing}
                disabled={disabled}
                onChange={(raw) => props.onQuantity(editing.line.key, raw)}
                onStep={(step) => props.onStep(editing.line.key, step)}
                onDone={() => onEdit(null)}
              />
              <LineDiscountFields
                priced={editing}
                disabled={disabled}
                cashier={props.cashier}
                onChange={(discount) =>
                  props.onDiscount(editing.line.key, discount)
                }
                onDone={() => onEdit(null)}
              />
              <LineNotes
                priced={editing}
                serverError={errorFor(editing.line.key)}
              />
              <div className="flex w-full gap-2">
                <Button
                  type="button"
                  variant="destructive"
                  className="h-11 flex-1"
                  disabled={disabled}
                  onClick={() => {
                    onEdit(null)
                    props.onRemove(editing.line.key)
                  }}
                >
                  Quitar
                </Button>
                <Button
                  type="button"
                  className="h-11 flex-1"
                  onClick={() => onEdit(null)}
                >
                  Listo
                </Button>
              </div>
            </div>
          </SheetContent>
        )}
      </Sheet>
    </>
  )
}
