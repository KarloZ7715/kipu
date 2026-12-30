import type { AuthProvider } from '@refinedev/core'
import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import { publishAuthEvent } from '@/lib/auth-sync'
import { wipeOtherTenants } from '@/lib/device-storage'
import {
  forgetPrincipal,
  readCachedPrincipal,
  rememberPrincipal,
} from '@/lib/principal-cache'
import { toHttpError } from '@/providers/data-provider'

export type Principal = components['schemas']['PrincipalBody']

type LoginParams = {
  email: string
  password: string
}

function mapLoginError(status: number, detail?: string) {
  if (status === 401) {
    return {
      name: 'Credenciales inválidas',
      message: 'Correo o contraseña incorrectos.',
    }
  }
  if (status === 403 && detail === 'This account is suspended.') {
    return {
      name: 'Cuenta suspendida',
      message: 'Esta cuenta está suspendida. Contacta a soporte.',
    }
  }
  return {
    name: 'Error de inicio de sesión',
    message: 'No pudimos iniciar sesión. Intenta de nuevo.',
  }
}

function adoptPrincipal(principal: Principal) {
  wipeOtherTenants(principal.tenant_id)
  rememberPrincipal(principal)
}

/**
 * Who is signed in. Only a request that got no answer falls back to the last
 * confirmed identity; any answer from the server is believed.
 */
async function fetchPrincipal(): Promise<Principal | null> {
  try {
    const { data, response } = await apiClient.GET('/auth/me')
    if (response.ok && data) {
      adoptPrincipal(data)
      return data
    }
    // A server failure says nothing about the session.
    if (response.status >= 500) return readCachedPrincipal()
    forgetPrincipal()
    return null
  } catch (error) {
    // fetch rejects with a TypeError when the request never got a response.
    return error instanceof TypeError ? readCachedPrincipal() : null
  }
}

/**
 * Signs in over whatever session there is, without signing out first, so local
 * drafts survive. Returns what went wrong, or null.
 */
export async function signIn({ email, password }: LoginParams) {
  try {
    const { error, response } = await apiClient.POST('/auth/login', {
      body: { email, password },
    })
    if (!response.ok) return mapLoginError(response.status, error?.detail)
  } catch {
    return {
      name: 'Error de conexión',
      message: 'No pudimos conectar con el servidor. Intenta de nuevo.',
    }
  }
  forgetPrincipal()
  await fetchPrincipal()
  publishAuthEvent('switch')
  return null
}

export async function getPinUsers() {
  const { data, error, response } = await apiClient.GET('/auth/pin-users')
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar los cajeros.')
  }
  return data.users
}

export async function switchCashier(userId: string, pin: string) {
  const { data, error, response } = await apiClient.POST('/auth/pin-switch', {
    body: { user_id: userId, pin },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cambiar de cajero.')
  }
  adoptPrincipal(data)
  publishAuthEvent('switch')
  return data
}

export const authProvider: AuthProvider = {
  login: async (params: LoginParams) => {
    const error = await signIn(params)
    return error
      ? { success: false, error }
      : { success: true, redirectTo: '/' }
  },

  logout: async () => {
    try {
      const { response } = await apiClient.POST('/auth/logout')
      if (response.ok) {
        forgetPrincipal()
        publishAuthEvent('logout')
        return {
          success: true,
          redirectTo: '/login',
        }
      }
    } catch {
      // Fall through to error return so the UI doesn't bounce back from /login.
    }
    return {
      success: false,
      error: {
        name: 'Error al cerrar sesión',
        message: 'No pudimos cerrar la sesión. Intenta de nuevo.',
      },
    }
  },

  check: async () =>
    (await fetchPrincipal())
      ? { authenticated: true }
      : { authenticated: false, redirectTo: '/login' },

  getIdentity: () => fetchPrincipal(),

  getPermissions: async () => (await fetchPrincipal())?.role ?? null,

  onError: async (error) => {
    const errObj = error as { status?: number; statusCode?: number } | null
    const status = errObj?.status ?? errObj?.statusCode

    if (status === 401) {
      forgetPrincipal()
      return {
        logout: true,
        redirectTo: '/login',
        error,
      }
    }

    // 403 means valid session without role permission; keep the user signed in.
    return { error }
  },
}
