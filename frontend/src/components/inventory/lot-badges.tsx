import type { LotStatus } from '@/lib/lots'
import { cn } from '@/lib/utils'

const PILL =
  'inline-flex h-5 shrink-0 items-center rounded-full px-2 text-[11px] font-semibold whitespace-nowrap'

/** Nothing for a lot far from expiring: there is no "all good" colour. */
export function LotStatusBadge({ status }: { status: LotStatus }) {
  if (!status) return null
  return (
    <span
      className={cn(
        PILL,
        status === 'expired'
          ? 'bg-destructive-tint text-destructive'
          : 'border border-maiz-ink/30 bg-paper-note text-maiz-ink',
      )}
    >
      {status === 'expired' ? 'Vencido' : 'Por vencer'}
    </span>
  )
}

export function MedicineBadge() {
  return <span className={cn(PILL, 'bg-monte-tint text-monte')}>Medicamento</span>
}
