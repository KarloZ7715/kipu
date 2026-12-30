// How a sale is paid. Mirrors ValidatePayments of backend/internal/pos/pricing.go:
// digital payments are exact, and only the cash remainder rounds to $ 50.
import { parseCashInput } from '@/lib/cash'
import { formatCopBigInt, parseCopInput } from '@/lib/money'
import { cashDueCents } from '@/lib/pos-cart'
import type { SalePayload } from '@/lib/pos-cart-store'

/** No credit or store balance yet: neither has a customer ledger. */
export type PayMethod =
  | 'cash'
  | 'nequi'
  | 'daviplata'
  | 'bre_b'
  | 'bank_transfer'
  | 'debit_card'
  | 'credit_card'

export const PAY_METHODS: ReadonlyArray<{ value: PayMethod; label: string }> = [
  { value: 'cash', label: 'Efectivo' },
  { value: 'nequi', label: 'Nequi' },
  { value: 'daviplata', label: 'Daviplata' },
  { value: 'bre_b', label: 'Bre-B' },
  { value: 'bank_transfer', label: 'Transferencia' },
  { value: 'debit_card', label: 'Datáfono Débito' },
  { value: 'credit_card', label: 'Datáfono Crédito' },
]

export type PaymentRow = {
  key: number
  method: PayMethod
  /** Ignored for cash, which takes what the others leave. */
  amountRaw: string
  reference: string
}

export type PaymentDraft = {
  /** False for one method that takes the whole sale. */
  mixed: boolean
  rows: PaymentRow[]
  /** What the customer hands over in cash; empty means exactly. */
  receivedRaw: string
}

export const INITIAL_PAYMENT: PaymentDraft = {
  mixed: false,
  rows: [{ key: 0, method: 'cash', amountRaw: '', reference: '' }],
  receivedRaw: '',
}

export type PaymentPlan = {
  /** What POST /sales takes, or null while something is wrong. */
  payments: SalePayload['payments'] | null
  /** Cash to collect, rounded to $ 50. Zero without cash. */
  cashDue: bigint
  /** What the digital payments leave to pay, before rounding. */
  remainder: bigint
  /** Negative while the customer has not handed over enough. */
  change: bigint
  /** Why it cannot be charged yet. */
  error: string | null
}

const amountOf = (raw: string): bigint | null => {
  const cents = parseCopInput(raw)
  return cents === null || cents <= 0n ? null : cents
}

export function planPayment(
  totalCents: bigint,
  draft: PaymentDraft,
): PaymentPlan {
  const plan: PaymentPlan = {
    payments: null,
    cashDue: 0n,
    remainder: 0n,
    change: 0n,
    error: null,
  }
  if (totalCents === 0n) return { ...plan, payments: [] }

  const cash = draft.rows.find((r) => r.method === 'cash')
  const digital = draft.rows.filter((r) => r.method !== 'cash')
  const payments: SalePayload['payments'] = []
  let paid = 0n
  let blank = false
  for (const row of digital) {
    const amount = draft.mixed ? amountOf(row.amountRaw) : totalCents
    if (amount === null) {
      blank = true
      continue
    }
    paid += amount
    const reference = row.reference.trim()
    payments.push({
      method: row.method,
      amount_cents: Number(amount),
      ...(reference && { reference_code: reference }),
    })
  }
  if (paid > totalCents) {
    return { ...plan, error: 'Los pagos digitales superan el total.' }
  }
  plan.remainder = totalCents - paid
  if (cash) plan.cashDue = cashDueCents(plan.remainder)

  if (blank) return { ...plan, error: 'Escribe el valor de cada medio.' }
  if (!cash) {
    return plan.remainder > 0n
      ? { ...plan, error: 'Falta completar el total.' }
      : { ...plan, payments }
  }
  if (plan.remainder === 0n) {
    return { ...plan, error: 'No queda nada en efectivo. Quita ese medio.' }
  }
  const received = draft.receivedRaw.trim()
  const tendered = received ? parseCashInput(received).cents : null
  if (received && tendered === null) {
    return { ...plan, error: 'Escribe un monto válido.' }
  }
  const handed = tendered === null ? plan.cashDue : BigInt(tendered)
  plan.change = handed - plan.cashDue
  if (plan.change < 0n) return { ...plan, error: 'Falta efectivo.' }
  payments.push({
    method: 'cash',
    amount_cents: Number(plan.cashDue),
    tendered_cents: Number(handed),
  })
  return { ...plan, payments }
}

const row = (
  key: number,
  method: PayMethod,
  amountRaw = '',
): PaymentRow => ({ key, method, amountRaw, reference: '' })

const nextKey = (rows: PaymentRow[]) =>
  Math.max(0, ...rows.map((r) => r.key)) + 1

/** The first method no row is using. */
const unused = (rows: PaymentRow[]): PayMethod =>
  PAY_METHODS.find(
    (m) => m.value !== 'cash' && !rows.some((r) => r.method === m.value),
  )?.value ?? 'nequi'

export function chooseMethod(method: PayMethod): PaymentDraft {
  return { mixed: false, rows: [row(0, method)], receivedRaw: '' }
}

/** From one method to rows: a digital one, and cash for what is left. */
export function splitPayment(draft: PaymentDraft): PaymentDraft {
  const [only] = draft.rows
  const other =
    only.method === 'cash'
      ? row(1, unused(draft.rows))
      : row(1, 'cash')
  return { mixed: true, rows: [only, other], receivedRaw: '' }
}

export function addPaymentRow(
  draft: PaymentDraft,
  plan: PaymentPlan,
): PaymentDraft {
  // Without cash to absorb it, the new row starts with what is missing.
  const hasCash = draft.rows.some((r) => r.method === 'cash')
  const missing =
    !hasCash && plan.remainder > 0n
      ? formatCopBigInt(plan.remainder).replace('$ ', '')
      : ''
  return {
    ...draft,
    rows: [
      ...draft.rows,
      row(nextKey(draft.rows), unused(draft.rows), missing),
    ],
  }
}

/** The last row standing takes the whole sale again. */
export function removePaymentRow(
  draft: PaymentDraft,
  key: number,
): PaymentDraft {
  const rows = draft.rows.filter((r) => r.key !== key)
  const hadCash = rows.some((r) => r.method === 'cash')
  return {
    mixed: rows.length > 1,
    rows: rows.length ? rows : INITIAL_PAYMENT.rows,
    receivedRaw: hadCash ? draft.receivedRaw : '',
  }
}

/** There is one cash row at most. */
export function setRowMethod(
  draft: PaymentDraft,
  key: number,
  method: PayMethod,
): PaymentDraft {
  if (
    method === 'cash' &&
    draft.rows.some((r) => r.key !== key && r.method === 'cash')
  ) {
    return draft
  }
  const rows = draft.rows.map((r) => (r.key === key ? { ...r, method } : r))
  const hasCash = rows.some((r) => r.method === 'cash')
  return { ...draft, rows, receivedRaw: hasCash ? draft.receivedRaw : '' }
}
