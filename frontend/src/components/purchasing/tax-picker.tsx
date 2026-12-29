import { ChevronDownIcon } from 'lucide-react'
import { useId } from 'react'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Switch } from '@/components/ui/switch'
import {
  defaultTaxRateForType,
  formatDecimalInput,
  TAX_TYPE_OPTIONS,
  taxTypeAllowsIncludesTax,
} from '@/lib/money'
import { type DraftLine, lineIncludesTax, taxLabel } from '@/lib/purchase-draft'

export function TaxPicker({
  line,
  costsIncludeTax,
  invalid,
  onPatch,
}: {
  line: DraftLine
  costsIncludeTax: boolean
  invalid: boolean
  onPatch: (patch: Partial<DraftLine>) => void
}) {
  const id = useId()
  const label = taxLabel(line.taxType, line.taxRate || '0')

  return (
    <Popover>
      <PopoverTrigger
        aria-label={`Impuesto de ${line.productName}: ${label}`}
        aria-invalid={invalid}
        className="flex h-10 w-full items-center justify-between gap-1 rounded-lg border border-input bg-card px-2.5 text-sm tabular-nums outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 aria-invalid:border-destructive max-md:h-11"
      >
        {label}
        <ChevronDownIcon
          className="size-3.5 text-muted-foreground"
          aria-hidden="true"
        />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 gap-1">
        <fieldset className="flex flex-col">
          <legend className="sr-only">Impuesto</legend>
          {TAX_TYPE_OPTIONS.map((option) => (
            <label
              key={option.value}
              className="flex min-h-10 cursor-pointer items-center gap-2 rounded-md px-2 hover:bg-muted"
            >
              <input
                type="radio"
                name={id}
                checked={line.taxType === option.value}
                onChange={() =>
                  onPatch({
                    taxType: option.value,
                    taxRate: formatDecimalInput(
                      defaultTaxRateForType(option.value),
                    ),
                  })
                }
                className="size-4 accent-monte"
              />
              {option.label}
            </label>
          ))}
        </fieldset>
        {line.taxType === 'inc' && (
          <label className="flex items-center justify-between gap-2 px-2">
            Tarifa INC (%)
            <Input
              inputMode="decimal"
              autoComplete="off"
              value={line.taxRate}
              onChange={(e) => onPatch({ taxRate: e.target.value })}
              className="h-10 w-20 text-right tabular-nums"
            />
          </label>
        )}
        {taxTypeAllowsIncludesTax(line.taxType) && (
          <label className="flex min-h-11 cursor-pointer items-center justify-between gap-2 border-t border-border px-2">
            {line.taxType === 'inc'
              ? 'Este costo ya trae el impoconsumo'
              : 'Este costo ya trae el IVA'}
            <Switch
              checked={lineIncludesTax(line, costsIncludeTax)}
              onCheckedChange={(checked) =>
                onPatch({
                  includesTax: checked === costsIncludeTax ? null : checked,
                })
              }
            />
          </label>
        )}
      </PopoverContent>
    </Popover>
  )
}
