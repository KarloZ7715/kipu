import type { AuthProvider } from '@refinedev/core'
import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'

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

async function fetchPrincipal(): Promise<Principal | null> {
  try {
    const { data, response } = await apiClient.GET('/auth/me')
    return response.ok && data ? data : null
  } catch {
    return null
  }
}

export const authProvider: AuthProvider = {
  login: async ({ email, password }: LoginParams) => {
    try {
      const { error, response } = await apiClient.POST('/auth/login', {
        body: { email, password },
      })

      if (response.ok) {
        return {
          success: true,
          redirectTo: '/',
        }
      }

      return {
        success: false,
        error: mapLoginError(response.status, error?.detail),
      }
    } catch {
      return {
        success: false,
        error: {
          name: 'Error de conexión',
          message: 'No pudimos conectar con el servidor. Intenta de nuevo.',
        },
      }
    }
  },

  logout: async () => {
    try {
      const { response } = await apiClient.POST('/auth/logout')
      if (response.ok) {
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

  check: async () => {
    try {
      const { response } = await apiClient.GET('/auth/me')
      if (response.ok) {
        return { authenticated: true }
      }
    } catch {
      // Treat network failures as unauthenticated.
    }
    return {
      authenticated: false,
      redirectTo: '/login',
    }
  },

  getIdentity: () => fetchPrincipal(),

  getPermissions: async () => (await fetchPrincipal())?.role ?? null,

  onError: async (error) => {
    const errObj = error as { status?: number; statusCode?: number } | null
    const status = errObj?.status ?? errObj?.statusCode

    if (status === 401) {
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
