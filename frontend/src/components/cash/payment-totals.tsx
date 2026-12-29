import type { components } from '@/api/schema'
import { PAYMENT_LABELS } from '@/lib/cash'
import { formatCop } from '@/lib/money'

/** The total and the number of payments of each method. */
export function PaymentTotals({
  totals,
}: {
  totals: components['schemas']['PaymentTotalBody'][]
}) {
  return (
    <dl className="flex flex-col gap-2 text-sm">
      {totals.map((total) => (
        <div key={total.method} className="flex justify-between gap-4">
          <dt>
            {PAYMENT_LABELS[total.method]}{' '}
            <span className="text-muted-foreground">
              ({total.payment_count}{' '}
              {total.payment_count === 1 ? 'pago' : 'pagos'})
            </span>
          </dt>
          <dd className="font-semibold tabular-nums">
            {formatCop(total.total_cents)}
          </dd>
        </div>
      ))}
    </dl>
  )
}
