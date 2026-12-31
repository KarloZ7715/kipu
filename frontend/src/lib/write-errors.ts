import { getCatalogErrorStatus } from '@/providers/data-provider'

/** The API found no free slot to check a PIN, so it wrote nothing. */
const BUSY_DETAIL = 'The server is busy. Try again.'

export const PIN_BUSY_MESSAGE =
  'Hay varios ingresos en curso. Intenta de nuevo en un momento.'

/** A 503 of the PIN gate. Any other 503 says nothing about the write. */
export function isPinBusy(err: unknown): boolean {
  return (
    getCatalogErrorStatus(err) === 503 &&
    (err as { detail?: string }).detail === BUSY_DETAIL
  )
}

/** No answer, or the server failed midway: the write may have been recorded. */
export function isUnconfirmed(err: unknown): boolean {
  if (isPinBusy(err)) return false
  const status = getCatalogErrorStatus(err)
  return status === undefined || status >= 500 || status === 408
}

/** What a rejected supervisor PIN says, or null when the error is another. */
export function pinErrorMessage(err: unknown): string | null {
  if (isPinBusy(err)) return PIN_BUSY_MESSAGE
  const status = getCatalogErrorStatus(err)
  if (status === 429) {
    return 'PIN bloqueado por varios intentos fallidos. Espera unos minutos o elige otro supervisor.'
  }
  const detail = (err as { detail?: string }).detail
  return status === 403 && detail === 'invalid PIN'
    ? 'PIN incorrecto. Vuelve a escribirlo.'
    : null
}
