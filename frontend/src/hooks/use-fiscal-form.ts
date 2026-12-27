import { useOnError } from '@refinedev/core'
import { useState } from 'react'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  type FiscalAction,
  type FiscalErrors,
  type FiscalField,
  type FiscalHistory,
  mapFiscalError,
} from '@/providers/fiscal-provider'

// In form order, so submitting focuses the first field with an error.
const FIELD_IDS: [FiscalField, string][] = [
  ['valid_from', 'fiscal-valid-from'],
  ['person_type', 'fiscal-person-type'],
  ['document_type', 'fiscal-document-type'],
  ['document_number', 'fiscal-document-number'],
  ['verification_digit', 'fiscal-verification-digit'],
  ['reason', 'fiscal-reason'],
  ['legal_name', 'fiscal-legal-name'],
  ['tax_regime', 'fiscal-tax-regime'],
  ['rut_responsibilities', 'fiscal-responsibilities'],
  ['invoicing_obligation', 'fiscal-obligation'],
  ['issuance_mode', 'fiscal-issuance'],
]

function focusFirstError(errors: FiscalErrors) {
  const id = FIELD_IDS.find(([field]) => errors[field])?.[1]
  if (id) document.getElementById(id)?.focus()
}

/**
 * Errors and submission shared by the fiscal dialogs. `onStale` reloads the
 * history when the API says this session was looking at old data.
 */
export function useFiscalForm(action: FiscalAction, onStale: () => void) {
  const { mutate: checkError } = useOnError()
  const [errors, setErrors] = useState<FiscalErrors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [isSaving, setIsSaving] = useState(false)

  const clearError = (field: FiscalField) => {
    setErrors((previous) => ({ ...previous, [field]: undefined }))
    setFormError(null)
  }

  const submit = async (
    found: FiscalErrors,
    save: () => Promise<FiscalHistory>,
    onSaved: (history: FiscalHistory) => void,
  ) => {
    if (isSaving) return
    setErrors(found)
    setFormError(null)
    if (Object.keys(found).length > 0) {
      focusFirstError(found)
      return
    }
    setIsSaving(true)
    try {
      onSaved(await save())
    } catch (err) {
      checkError(err)
      const mapped = mapFiscalError(err, action)
      setErrors(mapped.fields)
      setFormError(mapped.message)
      if (getCatalogErrorStatus(err) === 409 || mapped.fields.person_type) {
        onStale()
      }
      focusFirstError(mapped.fields)
    } finally {
      setIsSaving(false)
    }
  }

  return { errors, formError, isSaving, clearError, submit }
}
