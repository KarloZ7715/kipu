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
import { addDays, todayInColombia } from '@/lib/dates'
import {
  type FiscalChange,
  type FiscalField,
  type FiscalHistory,
  type FiscalProfile,
  createFiscalChange,
  mapFiscalError,
} from '@/providers/fiscal-provider'

type Errors = Partial<Record<FiscalField, string>>

type FormValues = {
  personType: FiscalProfile['person_type']
  legalName: string
  taxRegime: FiscalProfile['tax_regime']
  isSimple: boolean
  responsibilities: string
  obligation: FiscalProfile['invoicing_obligation']
  issuanceMode: FiscalProfile['issuance_mode']
}

function parseResponsibilities(raw: string): string[] {
  const codes = raw
    .toUpperCase()
    .split(/[\s,;]+/)
    .filter(Boolean)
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
}: {
  id: string
  options: { value: T; label: string }[]
  value: T | null
  onChange: (value: T) => void
  disabled?: boolean
  placeholder?: string
  invalid?: boolean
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
      <SelectTrigger id={id} className="w-full" aria-invalid={invalid}>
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
  const today = todayInColombia()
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
    personType: confirmedPerson,
    legalName: base.legal_name,
    taxRegime: base.tax_regime,
    isSimple: base.is_simple_regime,
    responsibilities: base.rut_responsibilities.join(', '),
    obligation: base.invoicing_obligation,
    issuanceMode: base.issuance_mode,
    ...edits,
  }
  const edit = (values: Partial<FormValues>) =>
    setEdits((previous) => ({ ...previous, ...values }))

  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [isSaving, setIsSaving] = useState(false)

  // Kipu cannot issue DIAN invoices yet, so that mode is only shown to a
  // business that already has it.
  const issuanceOptions = toOptions(ISSUANCE_LABELS).filter(
    (option) => option.value !== 'dian' || base.issuance_mode === 'dian',
  )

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
    } else if (profiles.some((p) => p.valid_from === validFrom)) {
      found.valid_from = 'Ya hay un perfil que empieza ese día.'
    }
    if (!personType) found.person_type = 'Elige el tipo de persona.'
    if (!legalName.trim()) {
      found.legal_name = 'Escribe el nombre o razón social.'
    }
    if (codes.some((code) => !/^[A-Z0-9-]{1,10}$/.test(code))) {
      found.rut_responsibilities = 'Revisa los códigos. Ejemplo: O-13, O-48.'
    }
    if (issuanceMode === 'dian' && obligation === 'unknown') {
      found.issuance_mode =
        'Confirma primero si debes facturar electrónicamente.'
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
    if (Object.keys(found).length > 0 || !personType) return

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
      const mapped = mapFiscalError(err)
      setErrors(mapped.fields)
      setFormError(mapped.message)
      // The date may be taken by this same change, sent before a network cut.
      if (mapped.fields.valid_from) onConflict()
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
                  onChange={(e) => {
                    setValidFrom(e.target.value)
                    clearError('valid_from')
                  }}
                  aria-invalid={Boolean(errors.valid_from)}
                  aria-describedby="fiscal-valid-from-help"
                />
                {errors.valid_from && (
                  <FieldError>{errors.valid_from}</FieldError>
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
                  onChange={(value) => {
                    edit({ personType: value })
                    clearError('person_type')
                  }}
                />
                {errors.person_type && (
                  <FieldError>{errors.person_type}</FieldError>
                )}
                <FieldDescription>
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
              />
              {errors.legal_name && (
                <FieldError>{errors.legal_name}</FieldError>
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
                  placeholder="O-13, O-48"
                  autoComplete="off"
                  onChange={(e) => {
                    edit({ responsibilities: e.target.value })
                    clearError('rut_responsibilities')
                  }}
                  aria-invalid={Boolean(errors.rut_responsibilities)}
                />
                {errors.rut_responsibilities && (
                  <FieldError>{errors.rut_responsibilities}</FieldError>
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
                    clearError('issuance_mode')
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
                  options={issuanceOptions}
                  value={issuanceMode}
                  invalid={Boolean(errors.issuance_mode)}
                  onChange={(value) => {
                    edit({ issuanceMode: value })
                    clearError('issuance_mode')
                  }}
                />
                {errors.issuance_mode && (
                  <FieldError>{errors.issuance_mode}</FieldError>
                )}
              </Field>
            </div>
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
              Guardar
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
