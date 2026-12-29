import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import {
  type CatalogHttpError,
  getCatalogErrorStatus,
  toHttpError,
} from '@/providers/data-provider'

export type User = components['schemas']['UserBody']
export type Supervisor = components['schemas']['PINUserBody']
export type UserAccess = NonNullable<components['schemas']['UserAccessBody']>
export type NewUser = components['schemas']['UserCreateInputBody']
export type UserChange = components['schemas']['UserUpdateInputBody']
export type UserField = 'full_name' | 'role' | 'email' | 'pin'
export type MyPin = Omit<components['schemas']['SetPINInputBody'], '$schema'>
export type MyPinField = keyof MyPin

type UserSaved = components['schemas']['UserSavedOutputBody']
type UserList = components['schemas']['UserListOutputBody']

export async function getUsers(): Promise<UserList> {
  const { data, error, response } = await apiClient.GET('/users')
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar los usuarios.',
    )
  }
  return data
}

/** Who can approve with a PIN: active owners and admins that have one. */
export async function getSupervisors(): Promise<Supervisor[]> {
  const { data, error, response } = await apiClient.GET('/auth/supervisors')
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar los supervisores.',
    )
  }
  return data.users
}

export async function createUser(body: NewUser): Promise<UserSaved> {
  const { data, error, response } = await apiClient.POST('/users', { body })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos crear el usuario.')
  }
  return data
}

/** Changes only the fields in `body`. */
export async function updateUser(
  id: string,
  body: UserChange,
): Promise<UserSaved> {
  const { data, error, response } = await apiClient.PATCH('/users/{id}', {
    params: { path: { id } },
    body,
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos guardar el usuario.',
    )
  }
  return data
}

export async function renewUserAccess(id: string): Promise<UserSaved> {
  const { data, error, response } = await apiClient.POST('/users/{id}/access', {
    params: { path: { id } },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos crear el enlace.')
  }
  return data
}

/** Sets the PIN of the user who is logged in. */
export async function setMyPin(body: MyPin): Promise<void> {
  const { error, response } = await apiClient.PUT('/auth/me/pin', { body })
  if (!response.ok) {
    throw toHttpError(response.status, error, 'No pudimos guardar el PIN.')
  }
}

/** Returns what is wrong with a supervisor PIN, with the rules of the API. */
export function validateSupervisorPin(pin: string): string | undefined {
  if (!/^[0-9]{6}$/.test(pin)) return 'El PIN debe tener 6 números.'
  if (
    /^(.)\1+$/.test(pin) ||
    '0123456789'.includes(pin) ||
    '9876543210'.includes(pin)
  ) {
    return 'Ese PIN es muy fácil de adivinar. No repitas el mismo número ni uses números seguidos, como 123456.'
  }
}

/** Maps an error of setMyPin to form fields, or to a general message. */
export function mapMyPinError(err: unknown): {
  fields: Partial<Record<MyPinField, string>>
  message: string | null
} {
  switch (getCatalogErrorStatus(err)) {
    case 401:
      return {
        fields: {},
        message: 'Tu sesión expiró. Inicia sesión de nuevo.',
      }
    case 403:
      return (err as CatalogHttpError).detail === 'Invalid password.'
        ? {
            fields: { current_password: 'La contraseña no es correcta.' },
            message: null,
          }
        : { fields: {}, message: 'Tu rol ya no puede tener un PIN.' }
    case 422:
      return { fields: { pin: 'Elige otro PIN de 6 números.' }, message: null }
    default:
      return {
        fields: {},
        message: 'No pudimos guardar el PIN. Intenta de nuevo.',
      }
  }
}

const FIELD_MESSAGES: Record<UserField, string> = {
  full_name: 'Revisa el nombre.',
  role: 'Elige un rol.',
  email: 'Ingresa un correo electrónico válido.',
  pin: 'El PIN debe tener de 4 a 6 números.',
}

const CONFLICT_MESSAGES: Record<string, string> = {
  'The business needs an active owner with a password.':
    'Es el único propietario que puede entrar. Primero, otro propietario debe crear su contraseña.',
  'The limit of active users who are not cashiers was reached.':
    'Llegaste al máximo de usuarios que no son cajeros. Desactiva a uno para agregar otro.',
  'The user is inactive or already has a password.':
    'Esta persona ya creó su contraseña o está inactiva.',
}

/** Maps an API error to form fields, or to a general message. */
export function mapUserError(err: unknown): {
  fields: Partial<Record<UserField, string>>
  message: string | null
} {
  const { detail, problemErrors } = err as CatalogHttpError
  switch (getCatalogErrorStatus(err)) {
    case 401:
      return {
        fields: {},
        message: 'Tu sesión expiró. Inicia sesión de nuevo.',
      }
    case 403:
      return {
        fields: {},
        message: 'Solo un propietario puede hacer este cambio.',
      }
    case 404:
      return { fields: {}, message: 'Esta persona ya no existe.' }
    case 409:
      return detail && CONFLICT_MESSAGES[detail]
        ? { fields: {}, message: CONFLICT_MESSAGES[detail] }
        : {
            fields: { email: 'Este correo ya se usa en Kipu.' },
            message: null,
          }
    case 422: {
      const fields: Partial<Record<UserField, string>> = {}
      for (const { location } of problemErrors ?? []) {
        const name = location?.replace(/^body\./, '') as UserField
        if (FIELD_MESSAGES[name]) fields[name] = FIELD_MESSAGES[name]
      }
      return {
        fields,
        message: Object.keys(fields).length
          ? null
          : 'Revisa los datos: hay un valor inválido.',
      }
    }
    default:
      return {
        fields: {},
        message: 'No pudimos guardar el cambio. Intenta de nuevo.',
      }
  }
}
