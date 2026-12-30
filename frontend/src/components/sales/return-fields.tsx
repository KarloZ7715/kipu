import { useId } from 'react'
import { Badge } from '@/components/ui/badge'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { PAYMENT_LABELS } from '@/lib/cash'
import { formatShortDate } from '@/lib/dates'
import { isMultiUnitFactor } from '@/lib/kardex'
import { formatCop, formatFactor } from '@/lib/money'
import { formatSaleTime, type Sale } from '@/lib/receipt'
import {
  DESTINATION_OUTCOMES,
  type Destination,
  destinationOf,
  quantityError,
  returnStatus,
  type ReturnableStock,
  type ReturnEntry,
  type SaleReturns,
} from '@/lib/returns'

const DESTINATIONS: { value: Destination; label: string }[] = [
  { value: 'restock', label: 'Se puede vender' },
  { value: 'writeoff', label: 'Dañado' },
]

/** How much of one lot of a line comes back, and what happens to it. */
export function StockRow({
  item,
  stock,
  entry,
  onChange,
}: {
  item: Sale['items'][number]
  stock: ReturnableStock
  entry: ReturnEntry
  onChange: (entry: ReturnEntry) => void
}) {
  const id = useId()
  const error = quantityError(stock, entry)
  return (
    <li className="flex flex-col gap-2.5 border-b border-border px-5 py-4">
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0 text-sm">
          <label htmlFor={id} className="font-semibold break-words">
            {item.product_name}
          </label>
          <div id={`${id}-help`} className="text-muted-foreground">
            {stock.lot_code && stock.expires_on && (
              <p>
                Lote {stock.lot_code}, {stock.expired ? 'venció' : 'vence'} el{' '}
                {formatShortDate(stock.expires_on)}
              </p>
            )}
            <p>
              Quedan {formatFactor(stock.remaining)} de{' '}
              {formatFactor(stock.sold)}
            </p>
            {isMultiUnitFactor(item.conversion_factor) && (
              <p>
                En unidades sueltas: {item.presentation_name} trae{' '}
                {formatFactor(item.conversion_factor)}
              </p>
            )}
          </div>
        </div>
        <Input
          id={id}
          inputMode="decimal"
          autoComplete="off"
          maxLength={16}
          placeholder="0"
          value={entry.quantity}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? `${id}-error` : `${id}-help`}
          onChange={(e) => onChange({ ...entry, quantity: e.target.value })}
          className="h-10 w-20 shrink-0 bg-card text-right tabular-nums"
        />
      </div>
      {error && <FieldError id={`${id}-error`}>{error}</FieldError>}
      {entry.quantity.trim() &&
        (stock.expired ? (
          <p className="text-sm text-muted-foreground">
            El lote venció: se da de baja y no vuelve a la venta.
          </p>
        ) : (
          <ToggleGroup
            aria-label={`Estado de ${item.product_name}`}
            value={[destinationOf(stock, entry)]}
            onValueChange={([next]) => {
              if (next) onChange({ ...entry, destination: next as Destination })
            }}
          >
            {DESTINATIONS.map((option) => (
              <ToggleGroupItem
                key={option.value}
                value={option.value}
                variant="outline"
                className="h-10 px-3 aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground aria-pressed:hover:bg-primary aria-pressed:hover:text-primary-foreground"
              >
                {option.label}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        ))}
    </li>
  )
}

export function Choice({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}) {
  const id = useId()
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Select
        items={options}
        value={value}
        onValueChange={(next) => next && onChange(next)}
      >
        <SelectTrigger id={id} className="h-10! w-full bg-card">
          <SelectValue />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {options.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    </Field>
  )
}

/** What came back from a sale so far. */
export function ReturnsSummary({
  returns,
  items,
}: {
  returns: SaleReturns['returns']
  /** The lines of the sale, to name what came back. */
  items: Sale['items']
}) {
  return (
    <section
      aria-labelledby="sale-returns"
      className="mx-auto mb-5 max-w-[80mm] rounded-lg border border-border bg-card p-4 text-sm break-words"
    >
      <h3 id="sale-returns" className="font-bold">
        {returnStatus(returns) === 'voided' ? 'Venta anulada' : 'Devoluciones'}
      </h3>
      <ul className="mt-2 flex flex-col divide-y divide-border">
        {returns.map((r) => (
          <li key={r.id} className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0">
            <p className="font-semibold">
              <time dateTime={r.created_at}>{formatSaleTime(r.created_at)}</time>
            </p>
            <ul className="flex flex-col gap-2">
              {r.items.map((returned) => {
                const item = items.find((i) => i.id === returned.sale_item_id)
                return (
                  <li
                    key={returned.allocation_id}
                    className="flex flex-col items-start gap-1"
                  >
                    <span>
                      {item?.product_name ?? 'Producto'}
                      <span className="block text-muted-foreground tabular-nums">
                        {formatFactor(returned.base_quantity)}{' '}
                        {item &&
                          (isMultiUnitFactor(item.conversion_factor)
                            ? 'unidades sueltas'
                            : item.presentation_name)}
                      </span>
                    </span>
                    <Badge
                      variant={
                        returned.destination === 'restock'
                          ? 'secondary'
                          : 'outline'
                      }
                    >
                      {DESTINATION_OUTCOMES[returned.destination]}
                    </Badge>
                  </li>
                )
              })}
            </ul>
            <div>
              {r.refunds.length === 0 && <p>Sin dinero por devolver</p>}
              {r.refunds.map((refund) => (
                <p
                  key={refund.method}
                  className="flex justify-between gap-3 tabular-nums"
                >
                  <span>{PAYMENT_LABELS[refund.method]}</span>
                  <span className="font-semibold">
                    {formatCop(refund.amount_cents)}
                  </span>
                </p>
              ))}
            </div>
            <p className="text-muted-foreground">
              Motivo: {r.reason}
              <br />
              Registró {r.created_by_name}
              {r.authorized_by_name && `, aprobó ${r.authorized_by_name}`}
            </p>
          </li>
        ))}
      </ul>
    </section>
  )
}
