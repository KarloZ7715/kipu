import { Button } from '@/components/ui/button'

/** Warns about pending sales before the count, without blocking the closing. */
export function HeldSalesWarning({
  count,
  onReview,
  onContinue,
}: {
  count: number
  onReview: () => void
  onContinue: () => void
}) {
  if (count === 0) return null
  return (
    <div
      role="alert"
      className="flex flex-col gap-3 rounded-lg border border-maiz bg-paper-note p-3"
    >
      <p className="text-sm font-bold text-maiz-ink">
        {count === 1
          ? 'Hay 1 venta en espera en este equipo.'
          : `Hay ${count} ventas en espera en este equipo.`}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={onReview}>
          Revisar en Vender
        </Button>
        <Button type="button" variant="outline" onClick={onContinue}>
          Seguir con el cierre
        </Button>
      </div>
    </div>
  )
}
