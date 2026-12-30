import { Trash2Icon } from 'lucide-react'
import { cn } from 'cn'
import { LineDiscountPopover } from '@/components/pos/discount-fields'
import {
  LineNotes,
  PresentationSelect,
  QuantityStepper,
} from '@/components/pos/line-controls'
import { LotPopover } from '@/components/pos/lot-picker'
import { Button } from '@/components/ui/button'
import { formatCop, formatCopBigInt } from '@/lib/money'
import type { CatalogItem } from '@/lib/pos-catalog-db'
import { hasLotChoice, lineName, type PricedLine } from '@/lib/pos-cart'
import type { PosCartLine, PosDiscount } from '@/lib/pos-cart-store'
import type { LineAction } from '@/lib/pos-checkout'

export type CartViewProps = {
  lines: PricedLine[]
  siblingsOf: (productId: string) => CatalogItem[]
  disabled: boolean
  selectedKey: string | null
  flashKey: string | null
  lineError: { key: string; message: string; actions: LineAction[] } | null
  sessionId: string
  isManager: boolean
  onPicks: (key: string, picks: PosCartLine['picks']) => void
  onLineAction: (key: string, action: LineAction) => void
  onWriteOff: (productId: string) => void
  /** Shows the help about the discount limit. */
  cashier: boolean
  onDiscount: (key: string, discount: PosDiscount | null) => void
  onSelect: (key: string) => void
  onQuantity: (key: string, raw: string) => void
  onStep: (key: string, step: 1 | -1) => void
  onPresentation: (key: string, item: CatalogItem) => void
  onRemove: (key: string) => void
  onDone: () => void
}

export function CartTable(props: CartViewProps) {
  const { lines, disabled, selectedKey, flashKey, lineError } = props
  return (
    <table className="w-full table-fixed text-sm">
      <thead className="sticky top-0 z-10 bg-card text-left text-xs text-muted-foreground">
        <tr className="border-b border-border">
          <th className="px-3 py-2 font-semibold">Producto</th>
          <th className="w-48 px-2 py-2 font-semibold">Cantidad</th>
          <th className="w-28 px-2 py-2 text-right font-semibold">Precio</th>
          <th className="w-32 px-2 py-2 text-right font-semibold">Total</th>
          <th className="w-12">
            <span className="sr-only">Quitar</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {lines.map((priced) => {
          const { line, item, totals } = priced
          const { key } = line
          return (
            <tr
              key={key}
              data-row={key}
              tabIndex={key === selectedKey ? 0 : -1}
              aria-selected={key === selectedKey}
              onFocus={() => props.onSelect(key)}
              onClick={() => props.onSelect(key)}
              className={cn(
                'h-13 border-b border-border outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-monte',
                key === selectedKey && 'bg-muted/60',
                key === flashKey && 'bg-monte-tint',
              )}
            >
              <td className="px-3 py-0.5">
                <p className="truncate font-semibold" title={lineName(priced)}>
                  {lineName(priced)}
                </p>
                <div className="flex flex-wrap items-center gap-2">
                  <PresentationSelect
                    priced={priced}
                    siblings={props.siblingsOf(line.productId)}
                    disabled={disabled}
                    onChange={(next) => props.onPresentation(key, next)}
                  />
                  {hasLotChoice(priced) && (
                    <LotPopover
                      priced={priced}
                      sessionId={props.sessionId}
                      isManager={props.isManager}
                      disabled={disabled}
                      onPicks={(picks) => props.onPicks(key, picks)}
                      onWriteOff={props.onWriteOff}
                    />
                  )}
                  <LineDiscountPopover
                    priced={priced}
                    disabled={disabled}
                    cashier={props.cashier}
                    onChange={(discount) => props.onDiscount(key, discount)}
                  />
                </div>
                <LineNotes
                  priced={priced}
                  serverError={lineError?.key === key ? lineError : null}
                  disabled={disabled}
                  onAction={(action) => props.onLineAction(key, action)}
                />
              </td>
              <td className="px-2">
                <QuantityStepper
                  priced={priced}
                  disabled={disabled}
                  onChange={(raw) => props.onQuantity(key, raw)}
                  onStep={(step) => props.onStep(key, step)}
                  onDone={props.onDone}
                />
              </td>
              <td className="px-2 text-right tabular-nums">
                {item ? formatCop(item.sale_price_cents) : '—'}
              </td>
              <td className="px-2 text-right font-bold tabular-nums">
                {totals ? formatCopBigInt(totals.lineTotalCents) : '—'}
              </td>
              <td className="pr-2 text-right">
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-lg"
                  aria-label={`Quitar ${lineName(priced)}`}
                  disabled={disabled}
                  onClick={() => props.onRemove(key)}
                >
                  <Trash2Icon />
                </Button>
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}
