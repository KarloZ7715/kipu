import { getCatalogErrorStatus } from '@/providers/data-provider'

/** What a rejected cashier switch says. */
export function pinSwitchErrorMessage(err: unknown): string {
  switch (getCatalogErrorStatus(err)) {
    case 401:
    case 403:
      return 'PIN incorrecto. Vuelve a escribirlo.'
    case 429:
      return 'PIN bloqueado por varios intentos. Espera unos minutos o elige otro cajero.'
    case undefined:
      return 'No pudimos conectar con el servidor. Intenta de nuevo.'
    default:
      return 'No pudimos cambiar de cajero. Intenta de nuevo.'
  }
}
