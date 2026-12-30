import { type RefObject, useId } from 'react'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  BUYER_ID_TYPES,
  type BuyerDraft,
  type BuyerErrors,
} from '@/lib/pos-buyer'

/** Who the sale is for, when not a final consumer. */
export function BuyerFields({
  value,
  errors,
  containerRef,
  onChange,
  onRemove,
}: {
  value: BuyerDraft
  errors: BuyerErrors
  containerRef: RefObject<HTMLFieldSetElement | null>
  onChange: (value: BuyerDraft) => void
  onRemove: () => void
}) {
  const id = useId()
  const text = (
    key: 'idNumber' | 'name' | 'email',
    label: string,
    maxLength: number,
    type: 'text' | 'email' = 'text',
  ) => (
    <Field data-invalid={errors[key] ? true : undefined}>
      <FieldLabel htmlFor={`${id}-${key}`}>{label}</FieldLabel>
      <Input
        id={`${id}-${key}`}
        type={type}
        autoComplete="off"
        maxLength={maxLength}
        value={value[key]}
        aria-invalid={errors[key] ? true : undefined}
        onChange={(e) => onChange({ ...value, [key]: e.target.value })}
        className="h-10 bg-card"
      />
      {errors[key] && <FieldError>{errors[key]}</FieldError>}
    </Field>
  )
  return (
    <fieldset
      ref={containerRef}
      className="flex flex-col gap-2 rounded-lg border border-border p-3"
    >
      <legend className="px-1 text-sm font-bold">Comprador</legend>
      <div className="grid grid-cols-1 items-start gap-2 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor={`${id}-type`}>Tipo de documento</FieldLabel>
          <select
            id={`${id}-type`}
            value={value.idType}
            onChange={(e) =>
              onChange({
                ...value,
                idType: e.target.value as BuyerDraft['idType'],
              })
            }
            className="h-10 w-full rounded-lg border border-input bg-card px-2 text-sm focus-visible:outline-2 focus-visible:outline-monte"
          >
            {BUYER_ID_TYPES.map((t) => (
              <option key={t.value} value={t.value}>
                {t.label}
              </option>
            ))}
          </select>
        </Field>
        {text('idNumber', 'Número de documento', 32)}
        {text('name', 'Nombre o razón social', 200)}
        {text('email', 'Correo (opcional)', 254, 'email')}
      </div>
      <Button
        type="button"
        variant="ghost"
        className="h-9 self-start"
        onClick={onRemove}
      >
        Volver a consumidor final
      </Button>
    </fieldset>
  )
}
