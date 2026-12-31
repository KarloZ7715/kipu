import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import type { Approval } from '@/lib/approval'
import { isPinBusy, isUnconfirmed } from '@/lib/write-errors'
import {
  type CatalogHttpError,
  getCatalogErrorStatus,
  toHttpError,
} from '@/providers/data-provider'

type Schemas = components['schemas']

export type CashRegister = Schemas['CashRegisterBody']
export type CashSession = Schemas['CashSessionBody']
export type CashSessionList = Schemas['CashSessionListOutputBody']
export type CashReport = Schemas['CashSessionReportOutputBody']
export type CashClosing = Schemas['CashClosingOutputBody']

type Result<T> = {
  data?: T
  error?: Schemas['ErrorModel']
  response: Response
}

function unwrap<T>({ data, error, response }: Result<T>, fallback: string): T {
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, fallback)
  }
  return data
}

export async function getCashRegisters(): Promise<CashRegister[]> {
  return unwrap(
    await apiClient.GET('/cash-registers'),
    'No pudimos cargar las cajas.',
  ).items
}

export async function openCashSession(
  registerId: string,
  openingCents: number,
): Promise<CashRegister> {
  return unwrap(
    await apiClient.POST('/cash-registers/{id}/sessions', {
      params: { path: { id: registerId } },
      body: { opening_cash_cents: openingCents },
    }),
    'No pudimos abrir el turno.',
  )
}

export type CashMovementInput = {
  /** A retry must send the same ID, so the cash does not move twice. */
  id: string
  amountCents: number
  reason: string
}

export async function depositCash(
  sessionId: string,
  { id, amountCents, reason }: CashMovementInput,
): Promise<void> {
  unwrap(
    await apiClient.POST('/cash-sessions/{id}/deposits', {
      params: { path: { id: sessionId } },
      body: { id, amount_cents: amountCents, reason },
    }),
    'No pudimos registrar la entrada.',
  )
}

export async function withdrawCash(
  sessionId: string,
  { id, amountCents, reason }: CashMovementInput,
  approval: Approval | null,
): Promise<void> {
  unwrap(
    await apiClient.POST('/cash-sessions/{id}/withdrawals', {
      params: { path: { id: sessionId } },
      body: {
        id,
        amount_cents: amountCents,
        reason,
        ...(approval && {
          approval: { user_id: approval.userId, pin: approval.pin },
        }),
      },
    }),
    'No pudimos registrar el retiro.',
  )
}

export async function closeCashSession(
  sessionId: string,
  countedCents: number,
  note: string,
): Promise<CashClosing> {
  return unwrap(
    await apiClient.POST('/cash-sessions/{id}/close', {
      params: { path: { id: sessionId } },
      body: { counted_cash_cents: countedCents, ...(note && { note }) },
    }),
    'No pudimos cerrar el turno.',
  )
}

export async function getCashSessions(paging: {
  limit: number
  offset: number
}): Promise<CashSessionList> {
  return unwrap(
    await apiClient.GET('/cash-sessions', { params: { query: paging } }),
    'No pudimos cargar los turnos.',
  )
}

export async function getCashReport(sessionId: string): Promise<CashReport> {
  return unwrap(
    await apiClient.GET('/cash-sessions/{id}', {
      params: { path: { id: sessionId } },
    }),
    'No pudimos cargar el turno.',
  )
}

export async function addCashSessionNote(
  sessionId: string,
  note: string,
): Promise<void> {
  unwrap(
    await apiClient.POST('/cash-sessions/{id}/notes', {
      params: { path: { id: sessionId } },
      body: { note },
    }),
    'No pudimos guardar la nota.',
  )
}

/** The movement was already recorded by an earlier attempt with the same ID. */
export function isRepeatedMovement(err: unknown): boolean {
  return (
    getCatalogErrorStatus(err) === 409 &&
    Boolean(
      (err as CatalogHttpError).problemErrors?.some(
        (problem) => problem.location === 'body.id',
      ),
    )
  )
}

/**
 * Whether a failed write leaves it unknown if the movement was recorded, now or
 * in an earlier attempt with the same ID. The API checks who asks and the PIN
 * before the ID, so a rejected or unchecked PIN on a retry does not mean that the
 * first attempt failed.
 */
export function stillUnconfirmed(err: unknown, wasUnconfirmed: boolean) {
  if (isUnconfirmed(err)) return true
  const status = getCatalogErrorStatus(err)
  return (
    wasUnconfirmed &&
    (status === 401 || status === 403 || status === 429 || isPinBusy(err))
  )
}

/** What a rejected cash operation says to the person at the register. */
export function cashErrorMessage(err: unknown): string {
  switch (getCatalogErrorStatus(err)) {
    case 401:
      return 'Tu sesión expiró. Inicia sesión de nuevo.'
    case 403:
      return 'No tienes permiso para esta operación.'
    case 404:
      return 'Esta caja ya no existe. Recarga la página.'
    case 409:
      switch ((err as CatalogHttpError).detail) {
        case 'cash session is closed':
          return 'Este turno ya se cerró. Recarga la página para ver el estado de la caja.'
        case 'cash register has an open session':
          return 'Esta caja ya tiene un turno abierto. Recarga la página para verlo.'
        case 'cash register is inactive':
          return 'Esta caja está desactivada.'
        default:
          return 'La caja cambió mientras trabajabas. Recarga la página.'
      }
    case 422:
      return 'Revisa los datos: hay un valor inválido.'
    default:
      return 'No pudimos completar la operación. Intenta de nuevo.'
  }
}
