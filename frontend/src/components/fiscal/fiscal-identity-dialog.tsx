import { type FormEvent, useState } from 'react'
import {
  DOCUMENT_LABELS,
  PERSON_TYPE_LABELS,
  toOptions,
} from '@/components/fiscal/fiscal-labels'
import { OptionSelect } from '@/components/fiscal/option-select'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useFiscalForm } from '@/hooks/use-fiscal-form'
import {
  type FiscalErrors,
  type FiscalHistory,
  type FiscalProfile,
  correctFiscalIdentity,
} from '@/providers/fiscal-provider'

const PERSON_OPTIONS = toOptions(PERSON_TYPE_LABELS)
const DOCUMENT_OPTIONS = toOptions(DOCUMENT_LABELS)

/** Fixes a mistyped document or person type in the whole history. */
export function FiscalIdentityDialog({
  current,
  onClose,
  onSaved,
  onStale,
}: {
  current: FiscalProfile
  onClose: () => void
  onSaved: (history: FiscalHistory) => void
  onStale: () => void
}) {
  const [personType, setPersonType] = useState(current.person_type)
  const [documentType, setDocumentType] = useState(current.document_type)
  const [documentNumber, setDocumentNumber] = useState(current.document_number)
  const [digit, setDigit] = useState(
    current.verification_digit === null
      ? ''
      : String(current.verification_digit),
  )
  const [reason, setReason] = useState('')
  const { errors, formError, isSaving, clearError, submit } = useFiscalForm(
    'identity',
    onStale,
  )
  const isNIT = documentType === 'nit'

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    const number = documentNumber.replace(/[.\s]/g, '').toUpperCase()
    const found: FiscalErrors = {}
    if (!personType) found.person_type = 'Elige el tipo de persona.'
    if (!/^[A-Z0-9]{3,20}$/.test(number)) {
      found.document_number = isNIT
        ? 'Escribe el NIT sin el dígito de verificación.'
        : 'Revisa el número del documento.'
    }
    if (isNIT && !/^[0-9]$/.test(digit.trim())) {
      found.verification_digit = 'Escribe el dígito que sale en el RUT.'
    }
    if (!reason.trim()) found.reason = 'Cuenta por qué lo corriges.'

    void submit(
      found,
      () =>
        correctFiscalIdentity({
          person_type: personType ?? 'natural',
          document_type: documentType,
          document_number: number,
          ...(isNIT ? { verification_digit: Number(digit) } : {}),
          reason: reason.trim(),
        }),
      onSaved,
    )
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !isSaving) onClose()
      }}
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex min-w-0 flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>Corregir NIT o tipo de persona</DialogTitle>
            <DialogDescription>
              Solo para datos mal escritos. Se corrigen en todo el historial.
            </DialogDescription>
          </DialogHeader>

          <p className="rounded-lg bg-paper-note px-3.5 py-3 text-sm text-foreground">
            Si pasaste de persona natural a SAS, no es una corrección: es otro
            NIT y necesitas crear un negocio nuevo.
          </p>

          <FieldGroup>
            <div className="grid gap-5 sm:grid-cols-2">
              <Field data-invalid={Boolean(errors.person_type) || undefined}>
                <FieldLabel htmlFor="fiscal-person-type">
                  Tipo de persona
                </FieldLabel>
                <OptionSelect
                  id="fiscal-person-type"
                  options={PERSON_OPTIONS}
                  value={personType}
                  placeholder="Elige una opción"
                  invalid={Boolean(errors.person_type)}
                  describedBy={
                    errors.person_type ? 'fiscal-person-type-error' : undefined
                  }
                  onChange={(value) => {
                    setPersonType(value)
                    clearError('person_type')
                  }}
                />
                {errors.person_type && (
                  <FieldError id="fiscal-person-type-error">
                    {errors.person_type}
                  </FieldError>
                )}
              </Field>

              <Field>
                <FieldLabel htmlFor="fiscal-document-type">
                  Documento
                </FieldLabel>
                <OptionSelect
                  id="fiscal-document-type"
                  options={DOCUMENT_OPTIONS}
                  value={documentType}
                  onChange={(value) => {
                    setDocumentType(value)
                    clearError('document_number')
                    clearError('verification_digit')
                  }}
                />
              </Field>
            </div>

            <div className="grid grid-cols-[minmax(0,1fr)_5.5rem] gap-5">
              <Field
                data-invalid={Boolean(errors.document_number) || undefined}
              >
                <FieldLabel htmlFor="fiscal-document-number">Número</FieldLabel>
                <Input
                  id="fiscal-document-number"
                  value={documentNumber}
                  inputMode={isNIT ? 'numeric' : 'text'}
                  maxLength={30}
                  autoComplete="off"
                  onChange={(e) => {
                    setDocumentNumber(e.target.value)
                    clearError('document_number')
                    clearError('verification_digit')
                  }}
                  aria-invalid={Boolean(errors.document_number)}
                  aria-describedby={
                    errors.document_number
                      ? 'fiscal-document-number-error'
                      : undefined
                  }
                />
                {errors.document_number && (
                  <FieldError id="fiscal-document-number-error">
                    {errors.document_number}
                  </FieldError>
                )}
              </Field>

              {isNIT && (
                <Field
                  data-invalid={Boolean(errors.verification_digit) || undefined}
                >
                  <FieldLabel htmlFor="fiscal-verification-digit">
                    DV
                  </FieldLabel>
                  <Input
                    id="fiscal-verification-digit"
                    value={digit}
                    inputMode="numeric"
                    maxLength={1}
                    autoComplete="off"
                    onChange={(e) => {
                      setDigit(e.target.value)
                      clearError('verification_digit')
                    }}
                    aria-invalid={Boolean(errors.verification_digit)}
                    aria-describedby={
                      errors.verification_digit
                        ? 'fiscal-verification-digit-error'
                        : undefined
                    }
                  />
                </Field>
              )}
            </div>
            {errors.verification_digit && (
              <FieldError id="fiscal-verification-digit-error" className="-mt-3">
                {errors.verification_digit}
              </FieldError>
            )}

            <Field data-invalid={Boolean(errors.reason) || undefined}>
              <FieldLabel htmlFor="fiscal-reason">Motivo</FieldLabel>
              <Input
                id="fiscal-reason"
                value={reason}
                maxLength={240}
                placeholder="Ej. Quedó mal escrito al crear el negocio"
                autoComplete="off"
                onChange={(e) => {
                  setReason(e.target.value)
                  clearError('reason')
                }}
                aria-invalid={Boolean(errors.reason)}
                aria-describedby={
                  errors.reason
                    ? 'fiscal-reason-error fiscal-reason-help'
                    : 'fiscal-reason-help'
                }
              />
              {errors.reason && (
                <FieldError id="fiscal-reason-error">{errors.reason}</FieldError>
              )}
              <FieldDescription id="fiscal-reason-help">
                Queda guardado en el historial.
              </FieldDescription>
            </Field>
          </FieldGroup>

          {formError && <FieldError>{formError}</FieldError>}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={onClose}
              disabled={isSaving}
            >
              Cancelar
            </Button>
            <Button type="submit" disabled={isSaving}>
              {isSaving && <Spinner data-icon="inline-start" />}
              Corregir
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
