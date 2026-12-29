import { useId, type ReactNode, type Ref } from 'react'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { sanitizeReason } from '@/lib/kardex'
import { cn } from '@/lib/utils'

/** A warm notice for something that changed or could not be confirmed. */
export function PaperNote({ children }: { children: ReactNode }) {
  return (
    <p
      role="status"
      className="rounded-lg border border-[#E2CF97] bg-paper-note px-3.5 py-2.5 text-[13px] leading-[18px] text-pretty text-foreground tabular-nums dark:border-border"
    >
      {children}
    </p>
  )
}

/** The reason someone types, shown in their handwriting. */
export function ReasonField({
  value,
  onChange,
  placeholder,
  error,
  ref,
  label = 'Motivo',
  autoFocus = false,
}: {
  label?: string
  autoFocus?: boolean
  value: string
  onChange: (value: string) => void
  placeholder: string
  error?: string
  ref?: Ref<HTMLInputElement>
}) {
  const id = useId()
  return (
    <Field data-invalid={error ? true : undefined}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input
        id={id}
        ref={ref}
        name="reason"
        autoFocus={autoFocus}
        autoComplete="off"
        maxLength={500}
        value={value}
        placeholder={placeholder}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-error` : undefined}
        onChange={(e) => onChange(sanitizeReason(e.target.value))}
        className={cn(
          'h-10 bg-card placeholder:font-sans placeholder:text-sm placeholder:font-normal placeholder:text-muted-foreground',
          value && 'font-hand text-[20px] font-bold text-anil md:text-[20px]',
        )}
      />
      {error && <FieldError id={`${id}-error`}>{error}</FieldError>}
    </Field>
  )
}
