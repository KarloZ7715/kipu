import { PAYMENT_LABELS } from '@/lib/cash'
import { wholeCop } from '@/lib/reports'
import type { SalesReport } from '@/providers/reports-provider'

/** What came in with each method, less what was given back. */
export function PaymentBreakdown({
  payments,
}: {
  payments: SalesReport['payments']
}) {
  const rows = payments
    .map((p) => ({ ...p, cents: p.paid_cents - p.refunded_cents }))
    .sort((a, b) => b.cents - a.cents)
  const max = Math.max(1, ...rows.map((r) => r.cents))
  return (
    <ul className="flex flex-col gap-3">
      {rows.map((row) => (
        <li key={row.method} className="flex flex-col gap-1.5">
          <p className="flex flex-wrap justify-between gap-x-3 text-[13px]">
            <span className="font-medium">{PAYMENT_LABELS[row.method]}</span>
            <span className="font-semibold tabular-nums">
              {wholeCop(row.cents)}
            </span>
          </p>
          <span
            aria-hidden="true"
            className="block h-2 overflow-hidden rounded-full bg-muted"
          >
            <span
              className="block h-full rounded-full bg-monte"
              style={{ width: `${Math.max(0, (row.cents / max) * 100)}%` }}
            />
          </span>
          {row.refunded_cents > 0 && (
            <p className="text-xs text-muted-foreground tabular-nums">
              Devolviste {wholeCop(row.refunded_cents)}
            </p>
          )}
        </li>
      ))}
    </ul>
  )
}
