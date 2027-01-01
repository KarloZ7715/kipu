// Charging a cart, and what each answer of POST /sales means for it.
import { type BaseUnit, formatCopBigInt, getBaseUnitShortLabel } from '@/lib/money'
import {
  markPaid,
  readCart,
  saveCart,
  type SalePayload,
} from '@/lib/pos-cart-store'
import { keepQuantityRaw } from '@/lib/pos-lots'
import type { Sale } from '@/lib/receipt'
import { formatMilli, parseQuantityInput } from '@/lib/stock'
import {
  isPinBusy,
  isUnconfirmed,
  pinErrorMessage,
} from '@/lib/write-errors'
import type { CatalogHttpError } from '@/providers/data-provider'

const BILLS_CENTS = [1_000_000n, 2_000_000n, 5_000_000n, 10_000_000n]

/**
 * The next three amounts above `dueCents` that a customer is likely to hand
 * over: the first multiple of each bill from $ 10.000 to $ 100.000.
 */
export function billSuggestions(dueCents: bigint): bigint[] {
  if (dueCents <= 0n) return []
  const amounts = new Set(
    BILLS_CENTS.map((bill) => (dueCents / bill + 1n) * bill),
  )
  return [...amounts].sort((a, b) => (a < b ? -1 : 1)).slice(0, 3)
}

const APPROVAL_REQUIRED = 'supervisor approval required'

export type SaleLineRef = {
  productId: string
  baseUnit: BaseUnit | undefined
  /** The presentation's conversion factor, in thousandths. */
  factorMilli?: bigint | null
  /** What the line sells, in base units. */
  baseMilli?: bigint | null
  /** Base units taken from each lot chosen by hand. */
  pickedMilli?: bigint[]
}

/** A way out of a rejected line, offered beside its message. */
export type LineAction =
  | { type: 'write_off'; productId: string }
  | { type: 'remove' }
  /** Sell what can still be sold, in presentations. */
  | { type: 'keep'; quantityRaw: string }
  | { type: 'auto_lot' }

export type SaleFailure =
  | { kind: 'total_changed'; totalCents: bigint }
  | { kind: 'already_paid'; saleId: string; saleNumber: number }
  | { kind: 'session_closed' }
  /** A cashier's discount needs a supervisor's PIN; nothing was recorded. */
  | { kind: 'approval_required' }
  /** The supervisor's PIN was refused or is locked. */
  | { kind: 'pin'; message: string }
  | { kind: 'buyer'; message: string }
  | { kind: 'line'; index: number; message: string; actions: LineAction[] }
  | { kind: 'other'; message: string }

/** Reads a definitive rejection. `lines` are in the order they were sent. */
export function mapSaleError(
  err: unknown,
  { isManager, lines }: { isManager: boolean; lines: SaleLineRef[] },
): SaleFailure {
  const { statusCode, detail, problemErrors } = err as CatalogHttpError
  const problem = problemErrors?.[0]
  const location = problem?.location ?? ''
  const value = (problem?.value ?? {}) as Record<string, unknown>
  const itemIndex = /^body\.items\[(\d+)\]/.exec(location)?.[1]
  const onLine = (
    index: number,
    message: string,
    actions: LineAction[] = [],
  ) => ({ kind: 'line' as const, index, message, actions })

  const pin = pinErrorMessage(err)
  if (pin) return { kind: 'pin', message: pin }
  if (statusCode === 403 && detail === APPROVAL_REQUIRED) {
    return { kind: 'approval_required' }
  }
  if (statusCode === 422 && location.startsWith('body.buyer')) {
    return { kind: 'buyer', message: 'Revisa los datos del comprador.' }
  }

  if (statusCode === 409) {
    if (location === 'body.total_cents') {
      return {
        kind: 'total_changed',
        totalCents: BigInt(value.total_cents as number),
      }
    }
    if (location === 'body.client_sale_id') {
      return {
        kind: 'already_paid',
        saleId: String(value.sale_id),
        saleNumber: Number(value.sale_number),
      }
    }
    if (detail === 'cash session is closed') return { kind: 'session_closed' }
    // Stock shortages name the line, and the lot when it was picked by hand;
    // older answers only say `body.items`.
    if (
      value.product_id !== undefined &&
      /^body\.items(\[\d+\](\.picks\[\d+\]\.batch_id)?)?$/.test(location)
    ) {
      const milli = (raw: unknown) => {
        const text = String(raw ?? '0')
        const sign = text.startsWith('-') ? -1n : 1n
        return (
          sign *
          (parseQuantityInput(text.replace('-', '').replace('.', ',')) ?? 0n)
        )
      }
      const available = milli(value.available)
      const expired = milli(value.expired_quantity)
      const requested = milli(value.requested)
      let index: number
      let picked: boolean
      if (itemIndex !== undefined) {
        index = Number(itemIndex)
        picked = value.batch_id !== undefined
      } else {
        // Only the product is known, which may be on several lines.
        // `requested` is what the failing line, or one of its picks, asked for.
        const own = lines.flatMap((l, i) =>
          l.productId === value.product_id ? [i] : [],
        )
        const auto = own.findLast(
          (i) => !lines[i].pickedMilli && lines[i].baseMilli === requested,
        )
        const byPick =
          auto === undefined && expired === 0n
            ? own.find((i) => lines[i].pickedMilli?.includes(requested))
            : undefined
        index = auto ?? byPick ?? own[0] ?? -1
        picked = byPick !== undefined
      }
      const unit = lines[index]?.baseUnit ?? 'unit'
      const label = unit === 'unit' ? 'unidades' : getBaseUnitShortLabel(unit)
      if (picked) {
        return onLine(
          index,
          `En el lote elegido solo quedan ${formatMilli(available)} ${label}.`,
          [{ type: 'auto_lot' }],
        )
      }
      if (expired > 0n) {
        const wayOut: LineAction = isManager
          ? { type: 'write_off', productId: String(value.product_id) }
          : { type: 'remove' }
        if (available <= 0n) {
          const next = isManager ? 'Dalas de baja.' : 'Avísale a un administrador.'
          return onLine(
            index,
            `Hay ${formatMilli(expired)} ${label}, pero están vencidas. ${next}`,
            [wayOut],
          )
        }
        const keep = keepQuantityRaw(
          available,
          lines[index]?.factorMilli ?? 0n,
          unit,
        )
        return onLine(
          index,
          `Solo puedes vender ${formatMilli(available)} ${label}. Otras ${formatMilli(expired)} están vencidas.`,
          [
            ...(keep === null
              ? []
              : [{ type: 'keep' as const, quantityRaw: keep }]),
            wayOut,
          ],
        )
      }
      return onLine(
        index,
        `No hay suficientes existencias: quedan ${formatMilli(available)} ${label}.`,
      )
    }
    if (/^body\.items\[\d+\]\.picks\[\d+\]\.batch_id$/.test(location)) {
      return onLine(
        Number(itemIndex),
        'Ese lote ya venció. Elige otro lote o usa Lote auto.',
        [{ type: 'auto_lot' }],
      )
    }
    if (itemIndex !== undefined) {
      return onLine(
        Number(itemIndex),
        'Este producto ya no está a la venta. Quítalo.',
      )
    }
    return {
      kind: 'other',
      message: 'El inventario cambió. Revisa la venta e intenta de nuevo.',
    }
  }
  if (statusCode === 404 && detail === 'cash session not found') {
    return { kind: 'session_closed' }
  }
  if (statusCode === 422 && itemIndex !== undefined) {
    return onLine(
      Number(itemIndex),
      location.includes('discount')
        ? 'Revisa el descuento de este producto.'
        : 'Revisa la cantidad de este producto.',
    )
  }
  const message =
    statusCode === 401
      ? 'Tu sesión expiró. Inicia sesión de nuevo.'
      : statusCode === 403
        ? 'No tienes permiso para registrar esta venta.'
        : 'No pudimos registrar la venta. Revisa los datos e intenta de nuevo.'
  return { kind: 'other', message }
}

export const totalChangedMessage = (before: bigint, after: bigint) =>
  `El total cambió: antes ${formatCopBigInt(before)}, ahora ${formatCopBigInt(after)}`

export type ChargeResult =
  | { status: 'paid'; sale: Sale }
  /** Nobody knows if it was recorded; the cart stays locked. */
  | { status: 'unconfirmed'; error: unknown }
  /** It was not recorded, unless the error says it had been before. */
  | { status: 'rejected'; error: unknown; payload: SalePayload }
  /** The cart is no longer here: paid or wiped from another tab. */
  | { status: 'gone' }
  /** This device could not store the attempt, so nothing was sent. */
  | { status: 'not_saved' }

/** A supervisor's PIN, sent with a sale and never stored. */
export type SaleApproval = { user_id: string; pin: string }

export type SaleRequest = SalePayload & { approval?: SaleApproval }

/**
 * Charges a cart. The body is stored before it is sent, and while its outcome
 * is unknown every retry sends that same body, whatever `payload` says. The
 * approval travels with this one request only.
 */
export async function chargeCart(
  tenantId: string,
  clientSaleId: string,
  payload: SalePayload | null,
  post: (body: SaleRequest) => Promise<Sale>,
  approval?: SaleApproval,
): Promise<ChargeResult> {
  const cart = readCart(tenantId, clientSaleId)
  if (!cart) return { status: 'gone' }
  const retry = cart.attempt !== null
  const source: SaleRequest | null = cart.attempt ?? payload
  if (!source) return { status: 'gone' }
  const { approval: _, ...body } = source
  if (!retry && !saveCart(tenantId, { ...cart, attempt: body })) {
    return { status: 'not_saved' }
  }

  try {
    const sale = await post(approval ? { ...body, approval } : body)
    markPaid(tenantId, clientSaleId, sale.sale_number)
    return { status: 'paid', sale }
  } catch (error) {
    const { statusCode, detail, problemErrors } =
      error as Partial<CatalogHttpError>
    // The server checks who asks before looking for the sale, so these say
    // nothing about an earlier attempt. Asking for a supervisor comes after
    // that look, so it proves the sale was never recorded.
    const silent =
      retry &&
      (statusCode === 401 ||
        statusCode === 403 ||
        statusCode === 429 ||
        isPinBusy(error)) &&
      detail !== APPROVAL_REQUIRED
    if (isUnconfirmed(error) || silent) return { status: 'unconfirmed', error }
    if (problemErrors?.[0]?.location === 'body.client_sale_id') {
      const value = problemErrors[0].value as { sale_number?: number }
      markPaid(tenantId, clientSaleId, value.sale_number ?? null)
    } else {
      saveCart(tenantId, { ...cart, attempt: null })
    }
    return { status: 'rejected', error, payload: body }
  }
}
