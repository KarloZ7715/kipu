import type { Ref } from 'react'
import { useId } from 'react'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'

/** An amount in pesos. Parse it with parseCopInputToCents. */
export function MoneyField({
  label,
  value,
  onChange,
  error,
  help,
  disabled,
  autoFocus,
  ref,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  error?: string
  help?: string
  disabled?: boolean
  autoFocus?: boolean
  ref?: Ref<HTMLInputElement>
}) {
  const id = useId()
  return (
    <Field data-invalid={error ? true : undefined}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <div className="relative">
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-muted-foreground"
        >
          $
        </span>
        <Input
          id={id}
          ref={ref}
          inputMode="decimal"
          autoComplete="off"
          autoFocus={autoFocus}
          maxLength={20}
          value={value}
          disabled={disabled}
          placeholder="0"
          aria-invalid={error ? true : undefined}
          aria-describedby={
            error ? `${id}-error` : help ? `${id}-help` : undefined
          }
          onChange={(e) => onChange(e.target.value)}
          className="h-10 bg-card pl-7 tabular-nums"
        />
      </div>
      {error ? (
        <FieldError id={`${id}-error`}>{error}</FieldError>
      ) : (
        help && <FieldDescription id={`${id}-help`}>{help}</FieldDescription>
      )}
    </Field>
  )
}
