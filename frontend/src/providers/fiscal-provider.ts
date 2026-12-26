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

export type FiscalField = keyof Omit<FiscalChange, '$schema'>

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

const FIELD_MESSAGES: Partial<Record<FiscalField, string>> = {
  valid_from:
    'La fecha debe ser posterior al primer perfil y máximo dentro de un año.',
  person_type:
    'El tipo de persona ya está confirmado. Si cambió, es otro NIT y necesita un negocio nuevo.',
  legal_name: 'Revisa el nombre o razón social.',
  rut_responsibilities: 
    'Usa los números que salen en el RUT. Ejemplo: 48, 49.',
  issuance_mode: 'Esta opción todavía no está disponible.',
}

/** Maps an API error to form fields, or to a general message. */
export function mapFiscalError(err: unknown): {
  fields: Partial<Record<FiscalField, string>>
  message: string | null
} {
  const status = getCatalogErrorStatus(err)
  if (status === 409) {
    return {
      fields: { valid_from: 'Ya hay un perfil que empieza ese día.' },
      message: null,
    }
  }
  if (status === 422) {
    const fields: Partial<Record<FiscalField, string>> = {}
    for (const detail of (err as CatalogHttpError).problemErrors ?? []) {
      const name = detail.location
        ?.replace(/^body\./, '')
        .replace(/[[.].*$/, '') as FiscalField | undefined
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
    message: 'No pudimos registrar el cambio. Intenta de nuevo.',
  }
}
