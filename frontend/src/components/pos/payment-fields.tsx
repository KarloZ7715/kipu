import { cn } from 'cn'
import { XIcon } from 'lucide-react'
import type { Dispatch, RefObject, SetStateAction } from 'react'
import { RoundingNote } from '@/components/pos/totals'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatCopBigInt } from '@/lib/money'
import { billSuggestions } from '@/lib/pos-checkout'
import {
  addPaymentRow,
  chooseMethod,
  PAY_METHODS,
  type PaymentDraft,
  type PaymentPlan,
  type PaymentRow,
  removePaymentRow,
  setRowMethod,
  splitPayment,
} from '@/lib/pos-payments'

const PILLS = PAY_METHODS.slice(0, 4)
const MORE = PAY_METHODS.slice(4)

type Props = {
  totalCents: bigint
  draft: PaymentDraft
  plan: PaymentPlan
  inputRef: RefObject<HTMLInputElement | null>
  onChange: Dispatch<SetStateAction<PaymentDraft>>
}

/** Focuses the field to type in, once it is on screen. */
const focusSoon = (ref: RefObject<HTMLInputElement | null>) =>
  requestAnimationFrame(() => ref.current?.focus())

function Change({ plan }: { plan: PaymentPlan }) {
  return (
    <div aria-live="polite" className="rounded-lg bg-monte-tint p-3">
      {plan.change < 0n ? (
        <p className="text-2xl font-extrabold text-destructive tabular-nums">
          Faltan {formatCopBigInt(-plan.change)}
        </p>
      ) : plan.payments === null ? (
        <p className="font-semibold text-destructive">{plan.error}</p>
      ) : (
        <>
          <p className="text-xs font-bold tracking-wider uppercase">Vueltas</p>
          <p className="text-4xl font-extrabold break-all tabular-nums">
            {formatCopBigInt(plan.change)}
          </p>
        </>
      )}
    </div>
  )
}

function ReferenceInput({
  row,
  onChange,
  inputRef,
}: {
  row: PaymentRow
  onChange: (reference: string) => void
  inputRef?: RefObject<HTMLInputElement | null>
}) {
  return (
    <Input
      ref={inputRef}
      autoComplete="off"
      maxLength={100}
      aria-label="Referencia (opcional)"
      placeholder="Referencia (opcional)"
      value={row.reference}
      onChange={(e) => onChange(e.target.value)}
      className="h-11 min-w-0 bg-card"
    />
  )
}

/** One method that takes the whole sale. */
function SinglePayment({
  totalCents,
  draft,
  plan,
  inputRef,
  onChange,
}: Props) {
  const row = draft.rows[0]
  const pick = (method: PaymentRow['method'], moveFocus = true) => {
    onChange(chooseMethod(method))
    if (moveFocus) focusSoon(inputRef)
  }
  const more = MORE.some((m) => m.value === row.method)
  const due = plan.cashDue
  return (
    <>
      <div role="group" aria-label="Medio de pago" className="flex flex-wrap gap-2">
        {PILLS.map((m) => (
          <Button
            key={m.value}
            type="button"
            variant="outline"
            aria-pressed={row.method === m.value}
            className={cn(
              'h-11',
              row.method === m.value && 'border-monte bg-monte-tint text-monte',
            )}
            onClick={() => pick(m.value)}
          >
            {m.label}
            {row.method === m.value && <span aria-hidden="true"> ✓</span>}
          </Button>
        ))}
        <select
          aria-label="Más medios de pago"
          value={more ? row.method : ''}
          onChange={(e) =>
            pick(e.target.value as PaymentRow['method'], false)
          }
          className={cn(
            'h-11 rounded-lg border border-border bg-background px-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-monte',
            more && 'border-monte bg-monte-tint text-monte',
          )}
        >
          <option value="" disabled>
            Más ▾
          </option>
          {MORE.map((m) => (
            <option key={m.value} value={m.value}>
              {m.label}
            </option>
          ))}
        </select>
      </div>
      {row.method === 'cash' ? (
        <>
          <p className="flex justify-between">
            <span className="flex items-center gap-2">
              En efectivo <RoundingNote />
            </span>
            <strong className="text-lg font-extrabold tabular-nums">
              {formatCopBigInt(due)}
            </strong>
          </p>
          <label className="flex flex-col gap-1.5 text-sm font-semibold">
            Recibido
            <Input
              ref={inputRef}
              inputMode="decimal"
              autoComplete="off"
              maxLength={20}
              value={draft.receivedRaw}
              placeholder={formatCopBigInt(due)}
              onChange={(e) =>
                onChange((d) => ({ ...d, receivedRaw: e.target.value }))
              }
              className="h-12 bg-card text-xl tabular-nums"
            />
          </label>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              className="h-11"
              onClick={() => {
                onChange((d) => ({ ...d, receivedRaw: '' }))
                inputRef.current?.focus()
              }}
            >
              Exacto
            </Button>
            {billSuggestions(due).map((bill) => (
              <Button
                key={String(bill)}
                type="button"
                variant="outline"
                className="h-11 tabular-nums"
                onClick={() => {
                  const receivedRaw = formatCopBigInt(bill).replace('$ ', '')
                  onChange((d) => ({ ...d, receivedRaw }))
                  inputRef.current?.focus()
                }}
              >
                {formatCopBigInt(bill)}
              </Button>
            ))}
          </div>
          <Change plan={plan} />
        </>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">
            Cobra exactamente{' '}
            <strong className="text-foreground tabular-nums">
              {formatCopBigInt(totalCents)}
            </strong>
          </p>
          <ReferenceInput
            row={row}
            inputRef={inputRef}
            onChange={(reference) =>
              onChange((d) => ({ ...d, rows: [{ ...d.rows[0], reference }] }))
            }
          />
        </>
      )}
      <Button
        type="button"
        variant="link"
        className="h-11 self-end text-monte"
        onClick={() => {
          onChange((d) => splitPayment(d))
          focusSoon(inputRef)
        }}
      >
        + Otro medio de pago
      </Button>
    </>
  )
}

function MixedPayment({ draft, plan, inputRef, onChange }: Props) {
  // Digital rows come first; cash takes what they leave.
  const rows = [...draft.rows].sort(
    (a, b) => Number(a.method === 'cash') - Number(b.method === 'cash'),
  )
  const hasCash = rows.some((r) => r.method === 'cash')
  const patch = (key: number, value: Partial<PaymentRow>) =>
    onChange((d) => ({
      ...d,
      rows: d.rows.map((r) => (r.key === key ? { ...r, ...value } : r)),
    }))
  return (
    <>
      <ul className="flex flex-col gap-3">
        {rows.map((row, i) => {
          const cash = row.method === 'cash'
          const name = PAY_METHODS.find((m) => m.value === row.method)!.label
          return (
            <li
              key={row.key}
              className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-2"
            >
              <select
                aria-label={`Medio ${i + 1}`}
                value={row.method}
                onChange={(e) =>
                  onChange((d) =>
                    setRowMethod(
                      d,
                      row.key,
                      e.target.value as PaymentRow['method'],
                    ),
                  )
                }
                className="h-11 min-w-0 rounded-lg border border-input bg-card px-2 text-sm focus-visible:outline-2 focus-visible:outline-monte"
              >
                {PAY_METHODS.filter(
                  (m) => m.value !== 'cash' || cash || !hasCash,
                ).map((m) => (
                  <option key={m.value} value={m.value}>
                    {m.label}
                  </option>
                ))}
              </select>
              {cash ? (
                <Input
                  readOnly
                  tabIndex={-1}
                  aria-label="Valor en efectivo"
                  value={formatCopBigInt(plan.cashDue)}
                  className="h-11 min-w-0 bg-muted tabular-nums"
                />
              ) : (
                <Input
                  ref={i === 0 ? inputRef : undefined}
                  inputMode="decimal"
                  autoComplete="off"
                  maxLength={20}
                  aria-label={`Valor en ${name}`}
                  placeholder="Valor"
                  value={row.amountRaw}
                  onChange={(e) => patch(row.key, { amountRaw: e.target.value })}
                  className="h-11 min-w-0 bg-card tabular-nums"
                />
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon-lg"
                className="size-11"
                aria-label={`Quitar ${name}`}
                onClick={() => {
                  onChange((d) => removePaymentRow(d, row.key))
                  focusSoon(inputRef)
                }}
              >
                <XIcon />
              </Button>
              <div className="col-span-3">
                {cash ? (
                  <div className="flex flex-col gap-1">
                    {plan.cashDue !== plan.remainder && (
                      <p className="text-xs text-muted-foreground">
                        {formatCopBigInt(plan.remainder)} redondeado a $ 50
                      </p>
                    )}
                    <Input
                      ref={rows.length === 1 ? inputRef : undefined}
                      inputMode="decimal"
                      autoComplete="off"
                      maxLength={20}
                      aria-label="Recibido en efectivo"
                      placeholder="Recibido (opcional)"
                      value={draft.receivedRaw}
                      onChange={(e) =>
                        onChange((d) => ({
                          ...d,
                          receivedRaw: e.target.value,
                        }))
                      }
                      className="h-11 bg-card tabular-nums"
                    />
                  </div>
                ) : (
                  <ReferenceInput
                    row={row}
                    onChange={(reference) => patch(row.key, { reference })}
                  />
                )}
              </div>
            </li>
          )
        })}
      </ul>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-xs text-muted-foreground">
          Solo el efectivo se redondea.
        </p>
        {rows.length < PAY_METHODS.length && (
          <Button
            type="button"
            variant="link"
            className="h-11 text-monte"
            onClick={() => onChange((d) => addPaymentRow(d, plan))}
          >
            + Otro medio de pago
          </Button>
        )}
      </div>
      {hasCash ? (
        <Change plan={plan} />
      ) : (
        <p aria-live="polite" className="font-semibold text-destructive">
          {plan.error}
          {plan.remainder > 0n && ` Faltan ${formatCopBigInt(plan.remainder)}.`}
        </p>
      )}
    </>
  )
}

export function PaymentFields(props: Props) {
  if (props.totalCents === 0n) {
    return (
      <p className="rounded-lg bg-monte-tint p-4 text-center text-xl font-extrabold">
        Nada por cobrar
      </p>
    )
  }
  return props.draft.mixed ? (
    <MixedPayment {...props} />
  ) : (
    <SinglePayment {...props} />
  )
}
