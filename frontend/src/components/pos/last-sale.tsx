import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { PAYMENT_LABELS } from '@/lib/cash'
import { formatCop } from '@/lib/money'
import { printReceipt } from '@/lib/print-receipt'
import type { Sale } from '@/lib/receipt'

export function LastSale({
  sale,
  compact,
  autoPrint,
  onAutoPrint,
}: {
  sale: Sale
  /** A new sale is on screen. */
  compact: boolean
  autoPrint: boolean
  onAutoPrint: (value: boolean) => void
}) {
  const { showError } = useKipuToast()
  const [printing, setPrinting] = useState(false)
  const change = sale.payments.reduce(
    (sum, p) => sum + (p.change_cents ?? 0),
    0,
  )

  const print = async () => {
    setPrinting(true)
    try {
      await printReceipt({ sale, copy: false })
    } catch {
      showError('No pudimos abrir la impresión. Intenta de nuevo.')
    }
    setTimeout(() => setPrinting(false), 1500)
  }
  const reprint = (
    <Button
      type="button"
      variant="outline"
      className="h-11"
      disabled={printing}
      onClick={() => void print()}
    >
      Reimprimir tiquete
    </Button>
  )

  if (compact) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted px-3 py-1 text-sm">
        <p>
          Última venta N.º {sale.sale_number} · Vueltas{' '}
          <strong className="tabular-nums">{formatCop(change)}</strong>
        </p>
        {reprint}
      </div>
    )
  }
  return (
    <section
      aria-label="Última venta"
      className="mx-auto flex w-full max-w-sm flex-col items-center gap-3 rounded-xl border border-border bg-card p-5 text-center"
    >
      <h2 className="text-sm font-bold">
        Última venta · N.º {sale.sale_number}
      </h2>
      <div>
        <p className="text-xs font-bold tracking-wider text-muted-foreground uppercase">
          Vueltas
        </p>
        <p className="text-[44px] leading-[52px] font-extrabold break-all tabular-nums">
          {formatCop(change)}
        </p>
      </div>
      <ul className="text-sm text-muted-foreground">
        {sale.payments.map((p) => (
          <li key={p.id}>
            {PAYMENT_LABELS[p.method]} {formatCop(p.amount_cents)}
            {p.tendered_cents !== null &&
              ` · Recibido ${formatCop(p.tendered_cents)}`}
          </li>
        ))}
      </ul>
      {reprint}
      <label className="flex min-h-11 items-center gap-2 text-sm">
        <Switch checked={autoPrint} onCheckedChange={onAutoPrint} />
        Imprimir siempre
      </label>
    </section>
  )
}
