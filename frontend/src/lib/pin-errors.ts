import { PIN_BUSY_MESSAGE } from '@/lib/write-errors'
import { getCatalogErrorStatus } from '@/providers/data-provider'

/** What a rejected cashier switch says. */
export function pinSwitchErrorMessage(err: unknown): string {
  switch (getCatalogErrorStatus(err)) {
    case 401:
    case 403:
      return 'PIN incorrecto. Vuelve a escribirlo.'
    case 429:
      return 'PIN bloqueado por varios intentos. Espera unos minutos o elige otro cajero.'
    case 503:
      return PIN_BUSY_MESSAGE
    case undefined:
      return 'No pudimos conectar con el servidor. Intenta de nuevo.'
    default:
      return 'No pudimos cambiar de cajero. Intenta de nuevo.'
  }
}

/** What a rejected PIN login on a trusted device says. */
export function deviceLoginErrorMessage(err: unknown): string {
  const detail = (err as { detail?: string } | null)?.detail
  switch (getCatalogErrorStatus(err)) {
    case 401:
      return 'Este equipo ya no está autorizado como caja.'
    case 403:
      return detail === 'This account is suspended.'
        ? 'Esta cuenta está suspendida. Contacta a soporte.'
        : 'PIN incorrecto. Vuelve a escribirlo.'
    case 429:
      // The API limits each PIN, and apart from it the attempts of the device.
      return detail?.startsWith('Too many login attempts')
        ? 'Demasiados intentos en este equipo. Espera unos minutos o entra con correo y contraseña.'
        : 'PIN bloqueado por varios intentos. Espera unos minutos o elige otro cajero.'
    case 503:
      return 'Hay varios ingresos en curso. Espera un segundo e intenta de nuevo.'
    case undefined:
      return 'No pudimos conectar con el servidor. Intenta de nuevo.'
    default:
      return 'No pudimos entrar. Intenta de nuevo.'
  }
}
