import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { AdjustStockDialog } from '@/components/inventory/adjust-stock-dialog'
import { CountRow } from '@/components/inventory/count-row'
import { PaperNote } from '@/components/inventory/form-parts'
import { TodaysCounts } from '@/components/inventory/todays-counts'
import {
  ProductSearch,
  type ProductSearchHandle,
} from '@/components/purchasing/product-search'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { useScanQueue } from '@/hooks/use-scan-queue'
import { isValidUuid, parseQtyToMilli } from '@/lib/kardex'
import { getBaseUnitShortLabel } from '@/lib/money'
import { stockBalances } from '@/lib/stock'
import { InventoryForbidden } from '@/pages/inventory/stock-alerts-page'
import type { Principal } from '@/providers/auth-provider'
import { lookupBarcode } from '@/providers/data-provider'
import {
  getProductBatches,
  type ProductBatch,
} from '@/providers/inventory-provider'
import { getProduct } from '@/providers/purchasing-provider'

const rowKeyOf = (b: ProductBatch) => `${b.batch_id}:${b.location_id}`

export function StockCountPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Conteo físico · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'cashier') return <InventoryForbidden />
  return <CountWorkspace />
}

function CountWorkspace() {
  const { mutate: checkError } = useOnError()
  const [params, setParams] = useSearchParams()
  const searchRef = useRef<ProductSearchHandle>(null)
  const linked = params.get('producto')
  const [productId, setProductId] = useState(() =>
    isValidUuid(linked) ? linked : null,
  )
  /** A product asked for while the current count is unsaved. */
  const [held, setHeld] = useState<string | null>(null)
  // Read after a save that may have started before the product was held.
  const heldRef = useRef<string | null>(null)
  const [name, setName] = useState('')
  const [notice, setNotice] = useState<string | null>(null)
  const [disposing, setDisposing] = useState<ProductBatch | null>(null)
  /** Bumped to start a written-off row again from the refreshed stock. */
  const [resets, setResets] = useState<Record<string, number>>({})
  const dirtyRows = useRef(new Set<string>())
  const cardRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!linked) return
    const next = new URLSearchParams(params)
    next.delete('producto')
    setParams(next, { replace: true })
  }, [linked, params, setParams])

  const onDirtyChange = useCallback((rowKey: string, dirty: boolean) => {
    if (dirty) dirtyRows.current.add(rowKey)
    else dirtyRows.current.delete(rowKey)
  }, [])

  const hold = (next: string | null) => {
    heldRef.current = next
    setHeld(next)
  }

  const open = (next: string) => {
    setNotice(null)
    if (next === productId) {
      cardRef.current
        ?.querySelector<HTMLInputElement>('input[name="counted_quantity"]')
        ?.focus()
    } else if (dirtyRows.current.size > 0) {
      hold(next)
    } else {
      hold(null)
      setName('')
      setProductId(next)
    }
  }

  /** Leaves the active product for the held one, or back to the search. */
  const leave = () => {
    const next = heldRef.current
    dirtyRows.current.clear()
    setProductId(next)
    hold(null)
    setName('')
    if (!next) requestAnimationFrame(() => searchRef.current?.focus())
  }

  const scan = async (code: string) => {
    searchRef.current?.close()
    try {
      const found = await lookupBarcode(code)
      if (found) open(found.product_id)
      else setNotice(`El código ${code} no está en tu catálogo.`)
    } catch (err) {
      checkError(err)
      setNotice(`No pudimos consultar el código ${code}. Vuelve a escanearlo.`)
    }
  }
  useScanQueue({ enabled: !disposing, onScan: scan })

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (disposing || event.key !== 'F2') return
      event.preventDefault()
      searchRef.current?.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [disposing])

  const snapshot = useQuery({
    // What was on hand when counting started: it is never refreshed under the
    // person counting, or the server could not tell that stock moved.
    queryKey: ['count-snapshot', productId],
    queryFn: () => getProductBatches(productId!),
    enabled: Boolean(productId),
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  })

  return (
    <div className="mx-auto flex max-w-[880px] flex-col gap-4 px-3 py-4 sm:px-6">
      <h1 className="text-xl font-extrabold tracking-tight">Conteo físico</h1>

      <div
        ref={cardRef}
        className="flex flex-col gap-4 rounded-xl border border-border bg-card p-4 shadow-2xs"
      >
        <div className="flex">
          <ProductSearch
            ref={searchRef}
            label="Buscar producto para contar"
            placeholder="Buscar por nombre o código…"
            onPick={(r) => open(r.product_id)}
          />
        </div>
        {notice && (
          <p role="alert" className="text-sm break-words text-destructive">
            {notice}
          </p>
        )}
        {held && (
          <PaperNote>Guarda primero el conteo de {name || 'este producto'}.</PaperNote>
        )}

        {!productId ? (
          <p className="py-4 text-center text-sm text-muted-foreground">
            Busca un producto (F2) o pasa su código por el lector.
          </p>
        ) : snapshot.data ? (
          <ActiveProduct
            key={productId}
            productId={productId}
            stock={snapshot.data}
            resets={resets}
            onName={setName}
            onDirtyChange={onDirtyChange}
            onDone={leave}
            onDispose={setDisposing}
          />
        ) : snapshot.isError ? (
          <div role="alert" className="flex flex-col items-center gap-3">
            <h2 className="text-center font-hand text-[27px] leading-[30px] font-bold text-monte">
              No pudimos cargar el stock
            </h2>
            <div className="flex gap-2">
              <Button variant="outline" onClick={() => void snapshot.refetch()}>
                Reintentar
              </Button>
              <Button variant="ghost" onClick={leave}>
                Cerrar
              </Button>
            </div>
          </div>
        ) : (
          <Skeleton className="h-32 w-full" />
        )}
      </div>

      <TodaysCounts />

      {productId && (
        <AdjustStockDialog
          open={Boolean(disposing)}
          onOpenChange={(next) => {
            if (!next) setDisposing(null)
          }}
          productId={productId}
          preferredBatchId={disposing?.batch_id ?? undefined}
          preferredLocationId={disposing?.location_id}
          preferredReason="expired"
          // Only the written-off row starts again: the others keep what was
          // saved or typed.
          onSaved={() => {
            if (!disposing) return
            const rowKey = rowKeyOf(disposing)
            void snapshot.refetch().then((result) => {
              if (result.isError) return
              setResets((r) => ({ ...r, [rowKey]: (r[rowKey] ?? 0) + 1 }))
            })
          }}
        />
      )}
    </div>
  )
}

function ActiveProduct({
  productId,
  stock,
  resets,
  onName,
  onDirtyChange,
  onDone,
  onDispose,
}: {
  productId: string
  stock: Awaited<ReturnType<typeof getProductBatches>>
  resets: Record<string, number>
  onName: (name: string) => void
  onDirtyChange: (rowKey: string, dirty: boolean) => void
  onDone: () => void
  onDispose: (balance: ProductBatch) => void
}) {
  const [pickedLocation, setPickedLocation] = useState<string | null>(null)
  const saved = useRef(new Set<string>())
  const product = useQuery({
    queryKey: ['purchase-product', productId],
    queryFn: () => getProduct(productId),
    retry: false,
  })

  useEffect(() => {
    onName(stock.product_name)
  }, [stock.product_name, onName])

  const balances = stockBalances(stock)
  const locations = [
    ...new Map(balances.map((b) => [b.location_id, b.location_name])),
  ].map(([value, label]) => ({ value, label }))
  const locationId = pickedLocation ?? locations[0]?.value
  const rows = balances.filter((b) => b.location_id === locationId)
  const presentations = (product.data?.presentations ?? []).filter(
    (p) => p.is_active && parseQtyToMilli(p.conversion_factor) > 1000n,
  )

  const onSaved = (rowKey: string) => {
    saved.current.add(rowKey)
    onDirtyChange(rowKey, false)
    if (rows.every((b) => saved.current.has(rowKeyOf(b)))) onDone()
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-lg font-bold break-words">{stock.product_name}</h2>
        <Button variant="ghost" className="h-10" onClick={onDone}>
          Cerrar
        </Button>
      </div>
      {locations.length > 1 && (
        <label className="flex max-w-64 flex-col gap-1 text-xs font-semibold">
          Sede
          <Select
            items={locations}
            value={locationId}
            onValueChange={(value) => setPickedLocation(value)}
          >
            <SelectTrigger className="h-10! w-full bg-card">
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {locations.map((l) => (
                  <SelectItem key={l.value} value={l.value}>
                    {l.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </label>
      )}
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          Este producto no tiene lotes. Recíbelo con una compra para poder
          contarlo.
        </p>
      ) : (
        rows.map((balance, index) => {
          const rowKey = rowKeyOf(balance)
          return (
            <div
              key={`${rowKey}:${resets[rowKey] ?? 0}`}
              className="border-t border-border pt-4"
            >
              <CountRow
                rowKey={rowKey}
                autoFocus={index === 0}
                productId={productId}
                productName={stock.product_name}
                unit={getBaseUnitShortLabel(stock.base_unit)}
                balance={balance}
                productActive={product.data?.is_active}
                presentations={presentations}
                onDirtyChange={onDirtyChange}
                onSaved={onSaved}
                onDispose={onDispose}
              />
            </div>
          )
        })
      )}
    </div>
  )
}
