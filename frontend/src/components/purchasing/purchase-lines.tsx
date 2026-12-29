import { Trash2Icon } from 'lucide-react'
import type { ReactNode } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { TaxPicker } from '@/components/purchasing/tax-picker'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  formatCopBigInt,
  formatDecimalInput,
  formatFactor,
  getBaseUnitShortLabel,
  parseDecimalToMilli,
} from '@/lib/money'
import {
  computeDraftLine,
  type DraftErrors,
  type DraftLine,
  isTaxOverride,
  lineIncludesTax,
  type LineField,
} from '@/lib/purchase-draft'
import { cn } from '@/lib/utils'
import type { ProductDetail } from '@/providers/data-provider'

type Props = {
  lines: DraftLine[]
  costsIncludeTax: boolean
  errors: DraftErrors['lines']
  products: ReadonlyMap<string, ProductDetail>
  today: string
  compact: boolean
  expandedKey: string | null
  onExpand: (key: string | null) => void
  onPatch: (key: string, patch: Partial<DraftLine>) => void
  onPresentation: (key: string, presentationId: string) => void
  onLotBlur: (line: DraftLine) => void
  /** The line whose last scanned unit can still move to a line of its own. */
  splitKey: string | null
  onSplit: () => void
  onRemove: (key: string) => void
}

const INPUT = 'h-10 scroll-mb-40 max-md:h-11'

/** The controls of one line, shared by the table row and the mobile card. */
function lineParts(line: DraftLine, props: Props) {
  const { costsIncludeTax, onPatch } = props
  const errors = props.errors[line.key] ?? {}
  const patch = (change: Partial<DraftLine>) => onPatch(line.key, change)
  const result = computeDraftLine(line, costsIncludeTax)
  const taxName = line.taxType === 'inc' ? 'INC' : 'IVA'

  const problem = (field: LineField): ReactNode =>
    errors[field] && (
      <p
        id={`${line.key}-${field}-error`}
        className="mt-1 text-xs text-destructive"
      >
        {errors[field]}
      </p>
    )
  const invalid = (field: LineField) => ({
    'aria-invalid': Boolean(errors[field]),
    'aria-describedby': errors[field]
      ? `${line.key}-${field}-error`
      : undefined,
  })

  const options =
    props.products
      .get(line.productId)
      ?.presentations.filter((p) => p.is_active) ?? []
  const presentation = (
    <>
      {options.length > 1 ? (
        <Select
          items={options.map((p) => ({ value: p.id, label: p.name }))}
          value={line.presentationId}
          onValueChange={(value) => {
            if (value) props.onPresentation(line.key, value)
          }}
        >
          <SelectTrigger
            aria-label={`Presentación de ${line.productName}`}
            {...invalid('presentation')}
            className="mt-1 max-w-full data-[size=default]:h-10"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {options.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      ) : (
        <p className="text-xs text-muted-foreground">
          {line.presentationName}
        </p>
      )}
      {problem('presentation')}
    </>
  )

  const factorMilli = parseDecimalToMilli(line.conversionFactor)
  const baseQty =
    result?.ok && factorMilli !== null && factorMilli > 1_000n
      ? formatFactor(
          `${result.baseQtyMilli / 1_000n}.${(result.baseQtyMilli % 1_000n).toString().padStart(3, '0')}`,
        )
      : null

  const quantity = (
    <>
      <Input
        data-field="quantity"
        aria-label={`Cantidad de ${line.productName}`}
        {...invalid('quantity')}
        inputMode="decimal"
        autoComplete="off"
        value={line.quantity}
        onChange={(e) => patch({ quantity: e.target.value })}
        className={cn(INPUT, 'text-right tabular-nums')}
      />
      {baseQty && (
        <p className="mt-1 text-xs text-muted-foreground tabular-nums">
          son {baseQty}&nbsp;{getBaseUnitShortLabel(line.baseUnit)}
        </p>
      )}
      {problem('quantity')}
    </>
  )

  const cost = (
    <>
      <Input
        data-field="cost"
        aria-label={`Costo de ${line.productName} por ${line.presentationName}`}
        {...invalid('cost')}
        inputMode="decimal"
        autoComplete="off"
        value={line.cost}
        onChange={(e) => patch({ cost: e.target.value })}
        className={cn(INPUT, 'text-right tabular-nums')}
      />
      <p className="mt-1 text-xs text-muted-foreground">
        por {line.presentationName}
      </p>
      {isTaxOverride(line, costsIncludeTax) && (
        <span className="mt-1 inline-block rounded-full bg-paper-note px-2 text-[11px] font-semibold text-maiz-ink">
          {lineIncludesTax(line, costsIncludeTax)
            ? `Ya trae ${taxName}`
            : `Sin ${taxName}`}
        </span>
      )}
      {problem('cost')}
    </>
  )

  const tax = (
    <>
      <TaxPicker
        line={line}
        costsIncludeTax={costsIncludeTax}
        invalid={Boolean(errors.tax)}
        onPatch={patch}
      />
      {problem('tax')}
    </>
  )

  const lot = line.requiresLot && (
    <>
      <Input
        data-field="lotCode"
        aria-label={`Lote de ${line.productName}`}
        {...invalid('lotCode')}
        autoComplete="off"
        autoCapitalize="characters"
        spellCheck={false}
        maxLength={64}
        value={line.lotCode}
        onChange={(e) => patch({ lotCode: e.target.value })}
        onBlur={() => props.onLotBlur(line)}
        className={cn(INPUT, 'font-mono uppercase')}
      />
      {problem('lotCode')}
    </>
  )

  const split = props.splitKey === line.key

  const expiry = line.requiresLot && (
    <>
      <Input
        data-field="expiresOn"
        type="date"
        aria-label={`Vencimiento de ${line.productName}`}
        {...invalid('expiresOn')}
        min={props.today}
        max="2100-12-31"
        value={line.expiresOn}
        onChange={(e) => patch({ expiresOn: e.target.value })}
        className={cn(INPUT, 'tabular-nums')}
      />
      {problem('expiresOn')}
    </>
  )

  const subtotal = (
    <>
      <p className="font-semibold tabular-nums">
        {result?.ok ? formatCopBigInt(result.baseCents) : '—'}
      </p>
      {result?.ok && lineIncludesTax(line, costsIncludeTax) && (
        <p className="text-xs text-muted-foreground tabular-nums">
          con {taxName} {formatCopBigInt(result.totalCents)}
        </p>
      )}
    </>
  )

  const remove = (
    <Button
      variant="ghost"
      size="icon-lg"
      className="size-10 max-md:size-11"
      aria-label={`Quitar ${line.productName}, ${line.presentationName}`}
      onClick={() => props.onRemove(line.key)}
    >
      <Trash2Icon />
    </Button>
  )

  return {
    result,
    presentation,
    quantity,
    cost,
    tax,
    lot,
    split,
    expiry,
    subtotal,
    remove,
  }
}

export function LotHelp() {
  return (
    <HelpNotePopover title="¿Dónde veo el lote?">
      Viene impreso en el empaque, junto a LOT o L. Si llegaron dos lotes, usa
      dos líneas.
    </HelpNotePopover>
  )
}

function LinesTable(props: Props) {
  const withLots = props.lines.some((line) => line.requiresLot)
  return (
    <div className="overflow-x-auto rounded-xl border border-border bg-card">
      <table
        className={cn(
          'w-full table-fixed text-sm',
          withLots ? 'min-w-[1060px]' : 'min-w-[760px]',
        )}
      >
        <caption className="sr-only">Productos de la compra</caption>
        <colgroup>
          <col />
          <col className="w-[104px]" />
          <col className="w-[136px]" />
          <col className="w-[136px]" />
          {withLots && (
            <>
              <col className="w-[132px]" />
              <col className="w-[148px]" />
            </>
          )}
          <col className="w-[132px]" />
          <col className="w-14" />
        </colgroup>
        <thead>
          <tr className="border-b border-border bg-background/60 text-left text-xs font-semibold text-muted-foreground [&>th]:px-2 [&>th]:py-2.5">
            <th scope="col" className="!pl-4">
              Producto
            </th>
            <th scope="col" className="text-right">
              Cantidad
            </th>
            <th scope="col" className="text-right">
              Costo
            </th>
            <th scope="col">IVA</th>
            {withLots && (
              <>
                <th scope="col">
                  <span className="flex items-center gap-2">
                    Lote <LotHelp />
                  </span>
                </th>
                <th scope="col">Vence</th>
              </>
            )}
            <th scope="col" className="text-right">
              Subtotal
            </th>
            <th scope="col">
              <span className="sr-only">Quitar</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {props.lines.map((line) => {
            const part = lineParts(line, props)
            return (
              <tr
                key={line.key}
                data-line={line.key}
                className="border-b border-border/60 align-top last:border-0 [&>td]:px-2 [&>td]:py-2.5"
              >
                <td className="!pl-4">
                  <p className="font-semibold break-words">
                    {line.productName}
                  </p>
                  {part.presentation}
                </td>
                <td>{part.quantity}</td>
                <td className="text-right">{part.cost}</td>
                <td>{part.tax}</td>
                {withLots && (
                  <>
                    <td>
                      {part.lot}
                      {part.split && (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          aria-keyshortcuts="Alt+L"
                          className="mt-1 border-monte/40 text-monte"
                          onClick={props.onSplit}
                        >
                          Es otro lote
                          <span className="font-normal text-muted-foreground">
                            Alt+L
                          </span>
                        </Button>
                      )}
                    </td>
                    <td>{part.expiry}</td>
                  </>
                )}
                <td className="text-right">{part.subtotal}</td>
                <td>{part.remove}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function CardField({
  label,
  children,
}: {
  label: ReactNode
  children: ReactNode
}) {
  return (
    <div className="min-w-0">
      <div className="mb-1 flex items-center gap-2 text-xs font-semibold text-muted-foreground">
        {label}
      </div>
      {children}
    </div>
  )
}

function LinesCards(props: Props) {
  return (
    <ul className="flex flex-col gap-2">
      {props.lines.map((line) => {
        const part = lineParts(line, props)
        const open = props.expandedKey === line.key
        const hasProblem = Boolean(props.errors[line.key])
        return (
          <li
            key={line.key}
            data-line={line.key}
            className={cn(
              'rounded-xl border bg-card',
              hasProblem ? 'border-destructive' : 'border-border',
            )}
          >
            <button
              type="button"
              aria-expanded={open}
              onClick={() => props.onExpand(open ? null : line.key)}
              className="flex min-h-14 w-full items-center justify-between gap-3 px-3 py-2 text-left"
            >
              <span className="min-w-0">
                <span className="block font-semibold break-words">
                  {line.productName}
                </span>
                <span className="block text-xs text-muted-foreground tabular-nums">
                  {line.quantity
                    ? `${formatDecimalInput(line.quantity)} × ${line.presentationName}`
                    : line.presentationName}
                </span>
              </span>
              <span className="shrink-0 text-sm font-semibold tabular-nums">
                {part.result?.ok
                  ? formatCopBigInt(part.result.baseCents)
                  : 'Incompleta'}
              </span>
            </button>
            {part.split && (
              <div className="mx-3 mb-3 flex items-center justify-between gap-3 rounded-lg bg-monte-tint px-3 py-1.5">
                <p className="min-w-0 text-sm break-words">
                  Sumaste 1 a{' '}
                  <span className="font-mono">
                    {line.lotCode.toUpperCase()}
                  </span>
                </p>
                <Button
                  type="button"
                  variant="outline"
                  className="h-11 shrink-0 text-monte"
                  onClick={props.onSplit}
                >
                  Es otro lote
                </Button>
              </div>
            )}
            {open && (
              <div className="flex flex-col gap-3 border-t border-border p-3">
                {part.presentation}
                <div className="grid grid-cols-2 items-start gap-3">
                  <CardField label="Cantidad">{part.quantity}</CardField>
                  <CardField label="Costo">{part.cost}</CardField>
                  <CardField label="IVA">{part.tax}</CardField>
                  {line.requiresLot && (
                    <>
                      <CardField
                        label={
                          <>
                            Lote <LotHelp />
                          </>
                        }
                      >
                        {part.lot}
                      </CardField>
                      <CardField label="Vence">{part.expiry}</CardField>
                    </>
                  )}
                </div>
                <div className="flex items-end justify-between gap-3">
                  <div>
                    <p className="text-xs text-muted-foreground">Subtotal</p>
                    {part.subtotal}
                  </div>
                  {part.remove}
                </div>
              </div>
            )}
          </li>
        )
      })}
    </ul>
  )
}

export function PurchaseLines(props: Props) {
  return props.compact ? <LinesCards {...props} /> : <LinesTable {...props} />
}
