import { type FormEvent, useState } from 'react'
import {
  ISSUANCE_LABELS,
  OBLIGATION_LABELS,
  PERSON_TYPE_LABELS,
  TAX_REGIME_LABELS,
  formatDocument,
  isUnconfirmed,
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
import { Switch } from '@/components/ui/switch'
import { useFiscalForm } from '@/hooks/use-fiscal-form'
import { addDays, addYears, formatLongDate, todayInColombia } from '@/lib/dates'
import {
  type FiscalChange,
  type FiscalErrors,
  type FiscalHistory,
  type FiscalProfile,
  correctFiscalProfile,
  createFiscalChange,
} from '@/providers/fiscal-provider'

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

/** Reads RUT codes such as "48"; also accepts the "O-48" invoice form. */
function parseResponsibilities(raw: string): string[] {
  const codes = raw
    .toUpperCase()
    .split(/[\s,;]+/)
    .filter(Boolean)
    .map((code) => code.replace(/^O-/, '').padStart(2, '0'))
  return [...new Set(codes)]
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
 * Registers a change from a new date or, with `target`, confirms or corrects
 * that profile on its same date. `profiles` is the history, newest first. Mount
 * it only while open, so each opening starts from the saved data.
 */
export function FiscalProfileDialog({
  current,
  target,
  profiles,
  onClose,
  onSaved,
  onStale,
}: {
  current: FiscalProfile
  target: FiscalProfile | null
  profiles: FiscalProfile[]
  onClose: () => void
  onSaved: (history: FiscalHistory, validFrom: string) => void
  onStale: () => void
}) {
  const today = todayInColombia()
  const lastStart = addYears(today, 1)
  const firstStart = profiles[profiles.length - 1].valid_from
  const confirmedPerson =
    profiles.find((profile) => profile.person_type !== null)?.person_type ??
    null

  const [chosenDate, setChosenDate] = useState(
    today > firstStart && !profiles.some((p) => p.valid_from === today)
      ? today
      : '',
  )
  const validFrom = target ? target.valid_from : chosenDate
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
  const { errors, formError, isSaving, clearError, submit } = useFiscalForm(
    target ? 'correct' : 'change',
    onStale,
  )

  const validate = (codes: string[]): FiscalErrors => {
    const found: FiscalErrors = {}
    if (target) {
      if (!personType) found.person_type = 'Elige el tipo de persona.'
    } else if (!validFrom) {
      found.valid_from = 'Elige desde qué día aplica.'
    } else if (validFrom < firstStart) {
      found.valid_from =
        'La fecha debe ser posterior al inicio del primer perfil.'
    } else if (validFrom > lastStart) {
      found.valid_from = 'La fecha debe ser máximo dentro de un año.'
    } else if (profiles.some((p) => p.valid_from === validFrom)) {
      found.valid_from = 'Ya hay un perfil que empieza ese día.'
    }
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

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    const codes = parseResponsibilities(responsibilities)
    const data: Omit<FiscalChange, 'valid_from'> = {
      legal_name: legalName.trim(),
      tax_regime: taxRegime,
      is_simple_regime: isSimple,
      rut_responsibilities: codes,
      invoicing_obligation: obligation,
      issuance_mode: issuanceMode,
    }
    void submit(
      validate(codes),
      () =>
        target
          ? correctFiscalProfile(target.id, {
              person_type: personType ?? 'natural',
              ...data,
            })
          : createFiscalChange({ valid_from: validFrom, ...data }),
      (history) => onSaved(history, validFrom),
    )
  }

  const title = !target
    ? 'Registrar un cambio'
    : isUnconfirmed(target)
      ? 'Confirmar datos'
      : 'Corregir datos'
  const description = !target
    ? 'Úsalo cuando algo cambió en una fecha, como el régimen de IVA. Lo que ya registraste no cambia.'
    : isUnconfirmed(target)
      ? `Copia los datos de tu RUT. Aplican desde el ${formatLongDate(target.valid_from)}.`
      : `Corrige lo que estaba mal desde el ${formatLongDate(target.valid_from)}. Si algo cambió después, registra un cambio.`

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
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            {!target && (
              <Field data-invalid={Boolean(errors.valid_from) || undefined}>
                <FieldLabel htmlFor="fiscal-valid-from">
                  Aplica desde
                </FieldLabel>
                <Input
                  id="fiscal-valid-from"
                  type="date"
                  className="sm:max-w-60"
                  value={validFrom}
                  min={addDays(firstStart, 1)}
                  max={lastStart}
                  onChange={(e) => {
                    setChosenDate(e.target.value)
                    clearError('valid_from')
                  }}
                  aria-invalid={Boolean(errors.valid_from)}
                  aria-describedby={
                    errors.valid_from ? 'fiscal-valid-from-error' : undefined
                  }
                />
                {errors.valid_from && (
                  <FieldError id="fiscal-valid-from-error">
                    {errors.valid_from}
                  </FieldError>
                )}
              </Field>
            )}

            {target && !confirmedPerson && (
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
                    edit({ personType: value })
                    clearError('person_type')
                  }}
                />
                {errors.person_type && (
                  <FieldError id="fiscal-person-type-error">
                    {errors.person_type}
                  </FieldError>
                )}
              </Field>
            )}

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
              día se aplican sus datos, y lo que guardes aquí no los modifica.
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
