import { useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { PrinterIcon } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { LoadError } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import {
  drawReceipt,
  getPaperWidth,
  type PaperWidth,
  printReceipt,
  savePaperWidth,
} from '@/lib/print-receipt'
import type { Sale } from '@/lib/receipt'
import { getSale } from '@/providers/sales-provider'

/** The receipt of a past sale, as it will print, to reprint it as a copy. */
export function ReceiptSheet({
  saleId,
  onClose,
}: {
  saleId: string | null
  onClose: () => void
}) {
  return (
    <Sheet
      open={saleId !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent
        side="right"
        className="gap-0 overflow-hidden overscroll-contain p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[440px]"
      >
        {saleId && <ReceiptView key={saleId} saleId={saleId} />}
      </SheetContent>
    </Sheet>
  )
}

function Preview({ sale, paper }: { sale: Sale; paper: PaperWidth }) {
  const ref = useRef<HTMLIFrameElement>(null)

  useEffect(() => {
    const frame = ref.current!
    let current = true
    void drawReceipt(frame, paper, { sale, copy: true }).then((height) => {
      if (current) frame.style.height = `${Math.ceil(height)}px`
    })
    return () => {
      current = false
    }
  }, [sale, paper])

  return (
    <iframe
      ref={ref}
      title={`Tiquete de la venta ${sale.sale_number}`}
      style={{ width: `${paper}mm` }}
      className="mx-auto block max-w-none shrink-0 bg-white shadow-md"
    />
  )
}

function ReceiptView({ saleId }: { saleId: string }) {
  const { mutate: checkError } = useOnError()
  const { showError } = useKipuToast()
  const [paper, setPaper] = useState(getPaperWidth)
  const [printing, setPrinting] = useState(false)
  const {
    data: sale,
    error,
    refetch,
  } = useQuery({
    queryKey: ['sale', saleId],
    queryFn: () => getSale(saleId),
    // A stored sale never changes.
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
  })
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const print = async () => {
    setPrinting(true)
    try {
      await printReceipt({ sale: sale!, copy: true })
    } catch {
      showError('No pudimos abrir la impresión. Intenta de nuevo.')
    }
    // Without a print dialog it ends at once, and a double click would print
    // two copies.
    setTimeout(() => setPrinting(false), 1500)
  }

  return (
    <>
      <SheetHeader className="shrink-0 gap-1 border-b border-border bg-card px-5 py-4 pr-12">
        <SheetTitle className="text-[19px] leading-6 font-extrabold tracking-tight">
          {sale ? `Venta N.º ${sale.sale_number}` : 'Venta'}
        </SheetTitle>
        <SheetDescription>
          Así sale el tiquete, marcado como copia.
        </SheetDescription>
      </SheetHeader>

      <div className="min-h-0 flex-1 overflow-auto bg-muted px-3 py-5">
        {sale ? (
          <Preview sale={sale} paper={paper} />
        ) : error ? (
          <LoadError
            compact
            title="No pudimos cargar la venta"
            onRetry={() => void refetch()}
          />
        ) : (
          <Skeleton className="mx-auto h-96 w-72" aria-busy="true" />
        )}
      </div>

      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-border bg-card px-5 py-4">
        <div className="flex items-center gap-2.5">
          <span id="receipt-paper" className="text-sm font-semibold">
            Papel
          </span>
          <ToggleGroup
            aria-labelledby="receipt-paper"
            value={[String(paper)]}
            onValueChange={([next]) => {
              if (!next) return
              const width = next === '58' ? 58 : 80
              setPaper(width)
              savePaperWidth(width)
            }}
          >
            {['58', '80'].map((width) => (
              <ToggleGroupItem
                key={width}
                value={width}
                variant="outline"
                className="h-10 px-3"
              >
                {width} mm
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>
        <Button size="lg" className="h-10" disabled={!sale || printing} onClick={print}>
          <PrinterIcon data-icon="inline-start" />
          Reimprimir
        </Button>
      </div>
    </>
  )
}
