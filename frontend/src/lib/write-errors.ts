import { getCatalogErrorStatus } from '@/providers/data-provider'

/** No answer, or the server failed midway: the write may have been recorded. */
export function isUnconfirmed(err: unknown): boolean {
  const status = getCatalogErrorStatus(err)
  return status === undefined || status >= 500 || status === 408
}

/** What a rejected supervisor PIN says, or null when the error is another. */
export function pinErrorMessage(err: unknown): string | null {
  const status = getCatalogErrorStatus(err)
  if (status === 429) {
    return 'PIN bloqueado por varios intentos fallidos. Espera unos minutos o elige otro supervisor.'
  }
  const detail = (err as { detail?: string }).detail
  return status === 403 && detail === 'invalid PIN'
    ? 'PIN incorrecto. Vuelve a escribirlo.'
    : null
}
