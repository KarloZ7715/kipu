import { useOnError } from '@refinedev/core'
import { type FormEvent, useState } from 'react'
import {
  ISSUANCE_LABELS,
  OBLIGATION_LABELS,
  PERSON_TYPE_LABELS,
  TAX_REGIME_LABELS,
  formatDocument,
} from '@/components/fiscal/fiscal-labels'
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
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { addDays, addYears, formatLongDate, todayInColombia } from '@/lib/dates'
import {
  type FiscalChange,
  type FiscalField,
  type FiscalHistory,
  type FiscalProfile,
  createFiscalChange,
  mapFiscalError,
} from '@/providers/fiscal-provider'
import { isConflictError } from '@/providers/data-provider'

type Errors = Partial<Record<FiscalField, string>>

type FormValues = {
  personType: FiscalProfile['person_type']
  legalName: string
  taxRegime: FiscalProfile['tax_regime']
  isSimple: boolean
  responsibilities: string
  obligation: FiscalProfile['invoicing_obligation']
  issuanceMode: FiscalChange['issuance_mode']
}

const MAX_RESPONSIBILITIES = 30

// In form order, so submitting focuses the first field with an error.
const FIELD_IDS: [FiscalField, string][] = [
  ['valid_from', 'fiscal-valid-from'],
  ['person_type', 'fiscal-person-type'],
  ['legal_name', 'fiscal-legal-name'],
  ['tax_regime', 'fiscal-tax-regime'],
  ['rut_responsibilities', 'fiscal-responsibilities'],
  ['invoicing_obligation', 'fiscal-obligation'],
  ['issuance_mode', 'fiscal-issuance'],
]

function focusFirstError(errors: Errors) {
  const id = FIELD_IDS.find(([field]) => errors[field])?.[1]
  if (id) document.getElementById(id)?.focus()
}

/** Reads RUT codes such as "48"; also accepts the "O-48" invoice form. */
function parseResponsibilities(raw: string): string[] {
  const codes = raw
    .toUpperCase()
    .split(/[\s,;]+/)
    .filter(Boolean)
    .map((code) => code.replace(/^O-/, '').padStart(2, '0'))
  return [...new Set(codes)]
}

function OptionSelect<T extends string>({
  id,
  options,
  value,
  onChange,
  disabled,
  placeholder,
  invalid,
  describedBy,
}: {
  id: string
  options: { value: T; label: string }[]
  value: T | null
  onChange: (value: T) => void
  disabled?: boolean
  placeholder?: string
  invalid?: boolean
  describedBy?: string
}) {
  return (
    <Select
      items={options}
      value={value}
      disabled={disabled}
      onValueChange={(next) => {
        if (next) onChange(next)
      }}
    >
      <SelectTrigger
        id={id}
        className="w-full"
        aria-invalid={invalid}
        aria-describedby={describedBy}
      >
        <SelectValue placeholder={placeholder} />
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
  )
}

function toOptions<T extends string>(labels: Record<T, string>) {
  return (Object.keys(labels) as T[]).map((value) => ({
    value,
    label: labels[value],
  }))
}

const PERSON_OPTIONS = toOptions(PERSON_TYPE_LABELS)
const REGIME_OPTIONS = toOptions(TAX_REGIME_LABELS)
const OBLIGATION_OPTIONS = toOptions(OBLIGATION_LABELS)
// The API rejects dian until Kipu can issue electronic documents.
const ISSUANCE_OPTIONS = toOptions(ISSUANCE_LABELS).filter(
  (option): option is { value: FormValues['issuanceMode']; label: string } =>
    option.value !== 'dian',
)

/**
 * Registers a new fiscal profile. `profiles` is the history, newest first.
 * Mount it only while open, so each opening starts from the saved data.
 */
export function FiscalChangeDialog({
  current,
  profiles,
  onClose,
  onSaved,
  onConflict,
}: {
  current: FiscalProfile
  profiles: FiscalProfile[]
  onClose: () => void
  onSaved: (history: FiscalHistory, validFrom: string) => void
  onConflict: () => void
}) {
  const { mutate: checkError } = useOnError()
  const today = todayInColombia()
  const lastStart = addYears(today, 1)
  const firstStart = profiles[profiles.length - 1].valid_from
  const confirmedPerson =
    profiles.find((profile) => profile.person_type !== null)?.person_type ??
    null

  const [validFrom, setValidFrom] = useState(
    today > firstStart && !profiles.some((p) => p.valid_from === today)
      ? today
      : '',
  )
  // Untouched fields follow the profile in force on the chosen date, so a
  // change dated after a scheduled one does not silently undo it.
  const [edits, setEdits] = useState<Partial<FormValues>>({})
  const base =
    (validFrom && profiles.find((p) => p.valid_from <= validFrom)) || current
  const {
    personType,
    legalName,
    taxRegime,
    isSimple,
    responsibilities,
    obligation,
    issuanceMode,
  }: FormValues = {
    legalName: base.legal_name,
    taxRegime: base.tax_regime,
    isSimple: base.is_simple_regime,
    responsibilities: base.rut_responsibilities.join(', '),
    obligation: base.invoicing_obligation,
    issuanceMode:
      base.issuance_mode === 'dian' ? 'internal' : base.issuance_mode,
    ...edits,
    // Another session may confirm it while this dialog is open.
    personType: confirmedPerson ?? edits.personType ?? null,
  }
  // The next profile replaces every field of this one on its start date.
  const next = validFrom
    ? profiles.findLast((p) => p.valid_from > validFrom)
    : undefined
  const edit = (values: Partial<FormValues>) =>
    setEdits((previous) => ({ ...previous, ...values }))

  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [isSaving, setIsSaving] = useState(false)

  const clearError = (field: FiscalField) => {
    setErrors((previous) => ({ ...previous, [field]: undefined }))
    setFormError(null)
  }

  const validate = (codes: string[]): Errors => {
    const found: Errors = {}
    if (!validFrom) {
      found.valid_from = 'Elige desde qué día aplica.'
    } else if (validFrom < firstStart) {
      found.valid_from =
        'La fecha debe ser posterior al inicio del primer perfil.'
    } else if (validFrom > lastStart) {
      found.valid_from = 'La fecha debe ser máximo dentro de un año.'
    } else if (profiles.some((p) => p.valid_from === validFrom)) {
      found.valid_from = 'Ya hay un perfil que empieza ese día.'
    }
    if (!personType) found.person_type = 'Elige el tipo de persona.'
    if (!legalName.trim()) {
      found.legal_name = 'Escribe el nombre o razón social.'
    }
    if (codes.some((code) => !/^[0-9]{2}$/.test(code))) {
      found.rut_responsibilities =
        'Usa los números que salen en el RUT. Ejemplo: 48, 49.'
    } else if (codes.length > MAX_RESPONSIBILITIES) {
      found.rut_responsibilities = `Escribe máximo ${MAX_RESPONSIBILITIES} códigos.`
    }
    return found
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (isSaving) return
    const codes = parseResponsibilities(responsibilities)
    const found = validate(codes)
    setErrors(found)
    setFormError(null)
    if (Object.keys(found).length > 0 || !personType) {
      focusFirstError(found)
      return
    }

    const change: FiscalChange = {
      valid_from: validFrom,
      person_type: personType,
      legal_name: legalName.trim(),
      tax_regime: taxRegime,
      is_simple_regime: isSimple,
      rut_responsibilities: codes,
      invoicing_obligation: obligation,
      issuance_mode: issuanceMode,
    }
    setIsSaving(true)
    try {
      onSaved(await createFiscalChange(change), validFrom)
    } catch (err) {
      checkError(err)
      const mapped = mapFiscalError(err)
      setErrors(mapped.fields)
      setFormError(mapped.message)
      // The date may be taken, or another session may have confirmed person_type.
      if (isConflictError(err) || mapped.fields.person_type) onConflict()
      focusFirstError(mapped.fields)
    } finally {
      setIsSaving(false)
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !isSaving) onClose()
      }}
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-xl">
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex min-w-0 flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>
              {confirmedPerson ? 'Registrar un cambio' : 'Confirmar datos'}
            </DialogTitle>
            <DialogDescription>
              Copia los datos de tu RUT. Después de guardar no se pueden editar;
              una corrección se registra con otra fecha.
            </DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <div className="grid gap-5 sm:grid-cols-2">
              <Field data-invalid={Boolean(errors.valid_from) || undefined}>
                <FieldLabel htmlFor="fiscal-valid-from">
                  Aplica desde
                </FieldLabel>
                <Input
                  id="fiscal-valid-from"
                  type="date"
                  value={validFrom}
                  min={addDays(firstStart, 1)}
                  max={lastStart}
                  onChange={(e) => {
                    setValidFrom(e.target.value)
                    clearError('valid_from')
                  }}
                  aria-invalid={Boolean(errors.valid_from)}
                  aria-describedby={
                    errors.valid_from
                      ? 'fiscal-valid-from-error fiscal-valid-from-help'
                      : 'fiscal-valid-from-help'
                  }
                />
                {errors.valid_from && (
                  <FieldError id="fiscal-valid-from-error">
                    {errors.valid_from}
                  </FieldError>
                )}
                <FieldDescription id="fiscal-valid-from-help">
                  Lo que ya registraste no cambia.
                </FieldDescription>
              </Field>

              <Field data-invalid={Boolean(errors.person_type) || undefined}>
                <FieldLabel htmlFor="fiscal-person-type">
                  Tipo de persona
                </FieldLabel>
                <OptionSelect
                  id="fiscal-person-type"
                  options={PERSON_OPTIONS}
                  value={personType}
                  disabled={confirmedPerson !== null}
                  placeholder="Elige una opción"
                  invalid={Boolean(errors.person_type)}
                  describedBy={
                    errors.person_type
                      ? 'fiscal-person-type-error fiscal-person-type-help'
                      : 'fiscal-person-type-help'
                  }
                  onChange={(value) => {
                    edit({ personType: value })
                    clearError('person_type')
                  }}
                />
                {errors.person_type && (
                  <FieldError id="fiscal-person-type-error">
                    {errors.person_type}
                  </FieldError>
                )}
                <FieldDescription id="fiscal-person-type-help">
                  {confirmedPerson
                    ? 'Si cambió, es otro NIT: necesitas un negocio nuevo.'
                    : 'No se puede cambiar después.'}
                </FieldDescription>
              </Field>
            </div>

            <Field data-invalid={Boolean(errors.legal_name) || undefined}>
              <FieldLabel htmlFor="fiscal-legal-name">
                Nombre o razón social
              </FieldLabel>
              <Input
                id="fiscal-legal-name"
                value={legalName}
                maxLength={240}
                autoComplete="organization"
                onChange={(e) => {
                  edit({ legalName: e.target.value })
                  clearError('legal_name')
                }}
                aria-invalid={Boolean(errors.legal_name)}
                aria-describedby={
                  errors.legal_name ? 'fiscal-legal-name-error' : undefined
                }
              />
              {errors.legal_name && (
                <FieldError id="fiscal-legal-name-error">
                  {errors.legal_name}
                </FieldError>
              )}
              <FieldDescription>{formatDocument(base)}</FieldDescription>
            </Field>

            <div className="grid gap-5 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="fiscal-tax-regime">
                  Régimen de IVA
                </FieldLabel>
                <OptionSelect
                  id="fiscal-tax-regime"
                  options={REGIME_OPTIONS}
                  value={taxRegime}
                  onChange={(value) => edit({ taxRegime: value })}
                />
              </Field>

              <Field
                data-invalid={
                  Boolean(errors.rut_responsibilities) || undefined
                }
              >
                <FieldLabel htmlFor="fiscal-responsibilities">
                  Responsabilidades del RUT
                </FieldLabel>
                <Input
                  id="fiscal-responsibilities"
                  value={responsibilities}
                  placeholder="48, 49"
                  autoComplete="off"
                  onChange={(e) => {
                    edit({ responsibilities: e.target.value })
                    clearError('rut_responsibilities')
                  }}
                  aria-invalid={Boolean(errors.rut_responsibilities)}
                  aria-describedby={
                    errors.rut_responsibilities
                      ? 'fiscal-responsibilities-error'
                      : undefined
                  }
                />
                {errors.rut_responsibilities && (
                  <FieldError id="fiscal-responsibilities-error">
                    {errors.rut_responsibilities}
                  </FieldError>
                )}
              </Field>
            </div>

            <Field orientation="horizontal">
              <Switch
                id="fiscal-simple"
                checked={isSimple}
                onCheckedChange={(checked) => edit({ isSimple: checked })}
              />
              <FieldLabel htmlFor="fiscal-simple">
                Estoy en el Régimen Simple de Tributación
              </FieldLabel>
            </Field>

            <div className="grid gap-5 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="fiscal-obligation">
                  ¿Debes facturar electrónicamente?
                </FieldLabel>
                <OptionSelect
                  id="fiscal-obligation"
                  options={OBLIGATION_OPTIONS}
                  value={obligation}
                  onChange={(value) => {
                    edit({ obligation: value })
                  }}
                />
                <FieldDescription>
                  Si tienes dudas, pregúntale a tu contador.
                </FieldDescription>
              </Field>

              <Field data-invalid={Boolean(errors.issuance_mode) || undefined}>
                <FieldLabel htmlFor="fiscal-issuance">
                  Cómo entregas tus comprobantes
                </FieldLabel>
                <OptionSelect
                  id="fiscal-issuance"
                  options={ISSUANCE_OPTIONS}
                  value={issuanceMode}
                  invalid={Boolean(errors.issuance_mode)}
                  describedBy={
                    errors.issuance_mode ? 'fiscal-issuance-error' : undefined
                  }
                  onChange={(value) => {
                    edit({ issuanceMode: value })
                    clearError('issuance_mode')
                  }}
                />
                {errors.issuance_mode && (
                  <FieldError id="fiscal-issuance-error">
                    {errors.issuance_mode}
                  </FieldError>
                )}
              </Field>
            </div>
          </FieldGroup>

          {next && (
            <p
              role="status"
              className="rounded-lg bg-paper-note px-3.5 py-3 text-sm text-foreground"
            >
              Ya hay un perfil desde el {formatLongDate(next.valid_from)}. Ese
              día se aplican sus datos y este cambio no los modifica.
            </p>
          )}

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
              Guardar
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
