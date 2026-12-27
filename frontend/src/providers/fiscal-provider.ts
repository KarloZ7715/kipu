import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import {
  type CatalogHttpError,
  getCatalogErrorStatus,
  toHttpError,
} from '@/providers/data-provider'

export type FiscalProfile = components['schemas']['FiscalProfileBody']
export type FiscalHistory = components['schemas']['FiscalHistoryOutputBody']
export type FiscalChange = components['schemas']['FiscalChangeInputBody']

export type FiscalCorrection =
  components['schemas']['FiscalCorrectionInputBody']
export type FiscalIdentity = components['schemas']['FiscalIdentityInputBody']

export type FiscalField = Exclude<
  keyof FiscalChange | keyof FiscalCorrection | keyof FiscalIdentity,
  '$schema'
>
export type FiscalErrors = Partial<Record<FiscalField, string>>
export type FiscalAction = 'change' | 'correct' | 'identity'

export async function getFiscalHistory(): Promise<FiscalHistory> {
  const { data, error, response } = await apiClient.GET('/fiscal-profiles')
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar el perfil fiscal.',
    )
  }
  return data
}

export async function createFiscalChange(
  body: FiscalChange,
): Promise<FiscalHistory> {
  const { data, error, response } = await apiClient.POST('/fiscal-profiles', {
    body,
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos registrar el cambio.',
    )
  }
  return data
}

/** Confirms or corrects a profile on its same start date. */
export async function correctFiscalProfile(
  id: string,
  body: FiscalCorrection,
): Promise<FiscalHistory> {
  const { data, error, response } = await apiClient.POST(
    '/fiscal-profiles/{id}/corrections',
    { params: { path: { id } }, body },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos guardar los datos.')
  }
  return data
}

/** Corrects the document or person type in the whole history. */
export async function correctFiscalIdentity(
  body: FiscalIdentity,
): Promise<FiscalHistory> {
  const { data, error, response } = await apiClient.POST(
    '/fiscal-profiles/identity-corrections',
    { body },
  )
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos guardar los datos.')
  }
  return data
}

const CONFLICT_MESSAGES: Record<FiscalAction, string> = {
  change: 'Confirma primero los datos de tu negocio.',
  correct:
    'Este perfil cambió mientras lo editabas. Revisa los datos y guarda de nuevo.',
  identity:
    'Ya no se puede corregir desde aquí porque el negocio factura con la DIAN. Escríbenos.',
}

const FIELD_MESSAGES: FiscalErrors = {
  valid_from:
    'La fecha debe ser posterior al primer perfil y máximo dentro de un año.',
  person_type:
    'El tipo de persona ya está confirmado. Corrígelo junto con el NIT.',
  document_number: 'Revisa el número del documento.',
  verification_digit: 'El dígito no corresponde a ese NIT. Revísalos en tu RUT.',
  reason: 'Revisa el motivo.',
  legal_name: 'Revisa el nombre o razón social.',
  rut_responsibilities:
    'Usa los números que salen en el RUT. Ejemplo: 48, 49.',
  issuance_mode: 'Esta opción todavía no está disponible.',
}

/** Maps an API error to form fields, or to a general message. */
export function mapFiscalError(
  err: unknown,
  action: FiscalAction,
): {
  fields: FiscalErrors
  message: string | null
} {
  const status = getCatalogErrorStatus(err)
  const locations = ((err as CatalogHttpError | null)?.problemErrors ?? []).map(
    (detail) =>
      detail.location?.replace(/^body\./, '').replace(/[[.].*$/, '') as
        | FiscalField
        | undefined,
  )
  if (status === 409) {
    return locations.includes('valid_from')
      ? {
          fields: { valid_from: 'Ya hay un perfil que empieza ese día.' },
          message: null,
        }
      : { fields: {}, message: CONFLICT_MESSAGES[action] }
  }
  if (status === 422) {
    const fields: FiscalErrors = {}
    for (const name of locations) {
      const message = name && FIELD_MESSAGES[name]
      if (name && message) fields[name] = message
    }
    return {
      fields,
      message: Object.keys(fields).length
        ? null
        : 'Revisa los datos: hay un valor inválido.',
    }
  }
  if (status === 401) {
    return { fields: {}, message: 'Tu sesión expiró. Inicia sesión de nuevo.' }
  }
  if (status === 403) {
    return {
      fields: {},
      message: 'Solo el propietario puede cambiar el perfil fiscal.',
    }
  }
  return {
    fields: {},
    message: 'No pudimos guardar los datos. Intenta de nuevo.',
  }
}
