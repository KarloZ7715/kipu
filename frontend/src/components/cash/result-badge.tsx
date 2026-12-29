import { Badge } from '@/components/ui/badge'
import { describeDiscrepancy } from '@/lib/cash'

const VARIANTS = {
  even: 'default',
  short: 'destructive',
  over: 'secondary',
} as const

/** The result of a session, or that it is still open. */
export function ResultBadge({
  discrepancyCents,
}: {
  discrepancyCents: number | null
}) {
  if (discrepancyCents === null) return <Badge variant="outline">Abierto</Badge>
  const { tone, label } = describeDiscrepancy(discrepancyCents)
  return <Badge variant={VARIANTS[tone]}>{label}</Badge>
}
