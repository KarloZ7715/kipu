import { useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { PrinterIcon, Undo2Icon } from 'lucide-react'
import { type RefObject, useEffect, useRef, useState } from 'react'
import { NoMatchPurchasesIllustration } from '@/components/purchasing/purchasing-illustrations'
import { ReturnsSummary } from '@/components/sales/return-fields'
import { type DismissGuard, ReturnView } from '@/components/sales/return-view'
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
  discardReceipt,
  drawReceipt,
  getPaperWidth,
  type PaperWidth,
  printReceipt,
  savePaperWidth,
} from '@/lib/print-receipt'
import type { Sale } from '@/lib/receipt'
import { type ReturnStatus, returnStatus } from '@/lib/returns'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import { getSale, getSaleReturns } from '@/providers/sales-provider'

/** The receipt of a past sale, as it will print, to reprint it as a copy. */
export function ReceiptSheet({
  saleId,
  onClose,
  openerRef,
}: {
  saleId: string | null
  onClose: () => void
  /** What opened the sheet, to give it the focus back. */
  openerRef: RefObject<HTMLElement | null>
}) {
  // Not the first control: Enter would change the paper without anyone asking.
  const titleRef = useRef<HTMLHeadingElement>(null)
  const [locked, setLocked] = useState(false)
  /** Set by the return form, so closing does not throw away what was typed. */
  const dismissRef = useRef<DismissGuard | null>(null)
  return (
    <Sheet
      open={saleId !== null}
      onOpenChange={(open, details) => {
        if (open) return
        if (dismissRef.current?.(details.reason === 'escape-key')) {
          details.cancel()
          return
        }
        if (!locked) onClose()
      }}
    >
      <SheetContent
        side="right"
        showCloseButton={!locked}
        initialFocus={titleRef}
        finalFocus={() =>
          openerRef.current?.isConnected ? openerRef.current : true
        }
        className="gap-0 overflow-hidden overscroll-contain p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[440px]"
      >
        {saleId && (
          <ReceiptView
            key={saleId}
            saleId={saleId}
            titleRef={titleRef}
            dismissRef={dismissRef}
            onLock={setLocked}
          />
        )}
      </SheetContent>
    </Sheet>
  )
}

function Preview({
  sale,
  paper,
  status,
}: {
  sale: Sale
  paper: PaperWidth
  status: ReturnStatus
}) {
  const ref = useRef<HTMLIFrameElement>(null)

  useEffect(() => {
    const frame = ref.current!
    let current = true
    const props = { sale, copy: true, returnStatus: status }
    void drawReceipt(frame, paper, props).then((height) => {
      if (current) frame.style.height = `${Math.ceil(height)}px`
    })
    return () => {
      current = false
      discardReceipt(frame)
    }
  }, [sale, paper, status])

  return (
    <iframe
      ref={ref}
      title={`Tiquete de la venta ${sale.sale_number}`}
      style={{ width: `${paper}mm` }}
      tabIndex={-1}
      className="pointer-events-none mx-auto block max-w-none shrink-0 bg-white shadow-md"
    />
  )
}

/** An unknown sale, or another user's for a cashier, is a 404: retrying is useless. */
export function SaleLoadError({
  error,
  onRetry,
}: {
  error: unknown
  onRetry: () => void
}) {
  if (getCatalogErrorStatus(error) !== 404) {
    return (
      <LoadError compact title="No pudimos cargar la venta" onRetry={onRetry} />
    )
  }
  return (
    <div role="alert" className="kx-blank">
      <NoMatchPurchasesIllustration />
      <h2 className="mt-4 font-hand text-[27px] leading-[30px] font-bold text-balance text-monte">
        No encontramos esa venta
      </h2>
      <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
        Revisa el enlace o búscala en la lista. Los cajeros solo ven las ventas
        que registraron.
      </p>
    </div>
  )
}

/** Only a receipt whose returns are known may print. */
export function ReprintButton({
  returns,
  disabled,
  onClick,
}: {
  returns: { data: unknown; isError: boolean; isFetching: boolean }
  disabled: boolean
  onClick: () => void
}) {
  return (
    <Button
      size="lg"
      className="h-10"
      disabled={
        disabled || !returns.data || returns.isError || returns.isFetching
      }
      onClick={onClick}
    >
      <PrinterIcon data-icon="inline-start" />
      Reimprimir
    </Button>
  )
}

function ReceiptView({
  saleId,
  titleRef,
  dismissRef,
  onLock,
}: {
  saleId: string
  titleRef: RefObject<HTMLHeadingElement | null>
  dismissRef: RefObject<DismissGuard | null>
  onLock: (locked: boolean) => void
}) {
  const { mutate: checkError } = useOnError()
  const { showError, showSuccess } = useKipuToast()
  const queryClient = useQueryClient()
  const [returning, setReturning] = useState(false)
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

  const returns = useQuery({
    queryKey: ['sale-returns', saleId],
    queryFn: () => getSaleReturns(saleId),
    enabled: Boolean(sale),
    staleTime: 0,
    retry: false,
  })
  const canReturn = returns.data?.stock.some((s) => s.remaining !== '0.000')

  // Back from the return form, the focus goes to the button that opened it, or
  // to the title once nothing is left to return.
  const returnRef = useRef<HTMLButtonElement>(null)
  const restoreFocus = useRef(false)
  const leaveReturn = () => {
    restoreFocus.current = true
    setReturning(false)
  }
  useEffect(() => {
    if (returning || !restoreFocus.current) return
    // The title holds it while the returns reload.
    if (returns.isFetching) return titleRef.current?.focus()
    restoreFocus.current = false
    ;(returnRef.current ?? titleRef.current)?.focus()
  }, [returning, returns.isFetching, titleRef])

  const print = async () => {
    setPrinting(true)
    try {
      // It may have been voided elsewhere since this opened.
      const latest = await returns.refetch()
      if (latest.isError || !latest.data) {
        showError('No pudimos comprobar las devoluciones. Intenta de nuevo.')
      } else {
        await printReceipt({
          sale: sale!,
          copy: true,
          returnStatus: returnStatus(latest.data.returns),
        })
      }
    } catch {
      showError('No pudimos abrir la impresión. Intenta de nuevo.')
    }
    // Without a print dialog it ends at once, and a double click would print
    // two copies.
    setTimeout(() => setPrinting(false), 1500)
  }

  if (returning && sale && returns.data) {
    return (
      <ReturnView
        sale={sale}
        returns={returns.data}
        onLock={onLock}
        dismissRef={dismissRef}
        onBack={leaveReturn}
        onSaved={(message) => {
          leaveReturn()
          showSuccess(message)
          // The money, the stock, and what is left to return changed.
          for (const key of [
            'sale-returns',
            'cash-registers',
            'cash-session',
            'cash-sessions',
            'stock-alerts',
            'negative-stock',
            'low-stock',
            'product-kardex',
            'product-batches',
          ]) {
            void queryClient.invalidateQueries({ queryKey: [key] })
          }
        }}
      />
    )
  }

  return (
    <>
      <SheetHeader className="shrink-0 gap-1 border-b border-border bg-card px-5 py-4 pr-12">
        <SheetTitle
          ref={titleRef}
          tabIndex={-1}
          className="text-[19px] leading-6 font-extrabold tracking-tight outline-none"
        >
          {sale ? `Venta N.º ${sale.sale_number}` : 'Venta'}
        </SheetTitle>
        <SheetDescription>
          Así sale el tiquete, marcado como copia.
        </SheetDescription>
      </SheetHeader>

      <div className="min-h-0 flex-1 overflow-auto bg-muted px-3 py-5">
        {returns.isError && (
          <div
            role="alert"
            className="mx-auto mb-5 flex max-w-[80mm] flex-col items-start gap-2 rounded-lg border border-destructive bg-card p-4 text-sm"
          >
            <p>
              No pudimos comprobar si esta venta está anulada o tiene
              devoluciones. No la reimprimas todavía.
            </p>
            <Button
              variant="outline"
              className="h-10"
              disabled={returns.isFetching}
              onClick={() => void returns.refetch()}
            >
              Reintentar
            </Button>
          </div>
        )}
        {sale && returns.data && returns.data.returns.length > 0 && (
          <ReturnsSummary
            returns={returns.data.returns}
            items={sale.items}
          />
        )}
        {sale && !returns.isPending ? (
          <Preview
            sale={sale}
            paper={paper}
            status={returnStatus(returns.data?.returns ?? [])}
          />
        ) : error ? (
          <SaleLoadError error={error} onRetry={() => void refetch()} />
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
                className="h-10 px-3 aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:font-bold aria-pressed:text-primary-foreground aria-pressed:hover:bg-primary aria-pressed:hover:text-primary-foreground data-[state=on]:bg-primary"
              >
                {width} mm
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>
        <div className="flex flex-wrap gap-2">
          {canReturn && (
            <Button
              ref={returnRef}
              variant="outline"
              size="lg"
              className="h-10"
              onClick={() => setReturning(true)}
            >
              <Undo2Icon data-icon="inline-start" />
              Devolver
            </Button>
          )}
          <ReprintButton
            returns={returns}
            disabled={!sale || printing}
            onClick={print}
          />
        </div>
      </div>
    </>
  )
}
