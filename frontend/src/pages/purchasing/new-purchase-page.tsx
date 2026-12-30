import { useGetIdentity, useList, useOnError } from '@refinedev/core'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeftIcon } from 'lucide-react'
import { type KeyboardEvent, useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import {
  ProductDrawer,
  type ProductDrawerState,
} from '@/components/catalog/product-drawer'
import {
  ProductSearch,
  type ProductSearchHandle,
} from '@/components/purchasing/product-search'
import { PurchaseLines } from '@/components/purchasing/purchase-lines'
import { PurchasingForbidden } from '@/components/purchasing/purchasing-forbidden'
import { SupplierCombobox } from '@/components/purchasing/supplier-combobox'
import {
  SupplierFormDialog,
  type SupplierDialogState,
} from '@/components/purchasing/supplier-form-dialog'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useMediaQuery } from '@/hooks/use-media-query'
import { usePurchaseDraft } from '@/hooks/use-purchase-draft'
import { usePurchaseSubmission } from '@/hooks/use-purchase-submission'
import { useScanQueue } from '@/hooks/use-scan-queue'
import { formatShortDate, todayInColombia } from '@/lib/dates'
import { isValidUuid } from '@/lib/kardex'
import { formatCopBigInt, formatDecimalInput } from '@/lib/money'
import {
  type DraftErrors,
  type DraftLine,
  draftStorageKey,
  draftTotals,
  emptyDraft,
  hasUnsavedData,
  incrementQuantity,
  isTaxOverride,
  lineFromLookup,
  lineFromProduct,
  type LotSplit,
  MAX_LINES,
  NO_ERRORS,
  normalizeLotCode,
  planProductLink,
  purchaseRefusal,
  splitLotLine,
  type PurchaseDraft,
} from '@/lib/purchase-draft'
import type { Principal } from '@/providers/auth-provider'
import {
  type Category,
  type LookupResult,
  lookupBarcode,
  type ProductDetail,
} from '@/providers/data-provider'
import { getProductBatches } from '@/providers/inventory-provider'
import {
  findReceivedPurchase,
  getProduct,
} from '@/providers/purchasing-provider'

export function NewPurchasePage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Nueva compra · Compras · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'cashier') return <PurchasingForbidden />
  return (
    <Reception
      key={user.user_id}
      storageKey={draftStorageKey(user.tenant_id, user.user_id)}
      canManage={user.role === 'owner' || user.role === 'admin'}
    />
  )
}

type ScanNotice =
  | { kind: 'unknown'; code: string }
  | { kind: 'failed'; code: string }
  | { kind: 'busy' }
  | { kind: 'inactive'; name: string }

const productKey = (id: string) => ['purchase-product', id]

/** Enter walks the fields of a line, then returns to the search. */
const FIELD_ORDER = ['quantity', 'cost', 'lotCode', 'expiresOn']

function Reception({
  storageKey,
  canManage,
}: {
  storageKey: string
  canManage: boolean
}) {
  const store = usePurchaseDraft(storageKey)
  const { draft, getDraft, update } = store
  const queryClient = useQueryClient()
  const { mutate: checkError } = useOnError()
  const compact = useMediaQuery('(max-width: 767px)')
  const today = todayInColombia()
  const searchRef = useRef<ProductSearchHandle>(null)
  const rootRef = useRef<HTMLDivElement>(null)

  const [errors, setErrors] = useState<DraftErrors>(NO_ERRORS)
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  const [scanNotice, setScanNotice] = useState<ScanNotice | null>(null)
  const [announcement, setAnnouncement] = useState('')
  // Only while the scan is fresh, so it is not part of the saved draft.
  const [lotSplit, setLotSplit] = useState<LotSplit | null>(null)
  const [splitDone, setSplitDone] = useState('')
  const [supplierDialog, setSupplierDialog] = useState<SupplierDialogState>({
    open: false,
  })
  const [drawer, setDrawer] = useState<ProductDrawerState>({ open: false })
  /** Why discarding is being asked: the second may duplicate a purchase. */
  const [confirmDiscard, setConfirmDiscard] = useState<
    'safe' | 'unverified' | null
  >(null)

  const productIds = [...new Set(draft.lines.map((l) => l.productId))]
  const products = useQueries({
    queries: productIds.map((id) => ({
      queryKey: productKey(id),
      queryFn: () => getProduct(id),
      placeholderData: undefined,
    })),
    combine: (results) =>
      new Map(
        results.flatMap((r) => (r.data ? [[r.data.id, r.data] as const] : [])),
      ),
  })

  const { result: categories } = useList<Category>({
    resource: 'categories',
    pagination: { mode: 'off' },
    queryOptions: { enabled: drawer.open },
  })

  const inRoot = (selector: string) =>
    rootRef.current?.querySelector<HTMLElement>(selector)

  const focusLine = (key: string, field = 'quantity') => {
    setExpandedKey(key)
    requestAnimationFrame(() =>
      inRoot(`[data-line="${key}"] [data-field="${field}"]`)?.focus(),
    )
  }

  const showErrors = (next: DraftErrors) => {
    setErrors(next)
    const firstLine = getDraft().lines.find((l) => next.lines[l.key])
    if (firstLine) setExpandedKey(firstLine.key)
    // Two frames: the form stops being inert before the field can take focus.
    requestAnimationFrame(() =>
      requestAnimationFrame(() => inRoot('[aria-invalid="true"]')?.focus()),
    )
  }

  /** A change by the user, ignored while the draft is being posted. */
  const edit = (change: (current: PurchaseDraft) => PurchaseDraft) => {
    if (!submission.isBusy()) update(change)
  }

  const patchDraft = (patch: Partial<PurchaseDraft>) =>
    edit((current) => ({ ...current, ...patch }))

  const patchHeader = (
    patch: Partial<PurchaseDraft>,
    field: keyof DraftErrors['header'],
  ) => {
    patchDraft(patch)
    setErrors((prev) => {
      const header = { ...prev.header }
      delete header[field]
      return { ...prev, header }
    })
    submission.setNotice(null)
  }

  /** An edit by hand settles what the last scan meant. */
  const settleSplit = (key: string, patch: Partial<DraftLine>) => {
    const line = getDraft().lines.find((l) => l.key === key)
    if (!line || submission.isBusy()) return
    const changed =
      (patch.quantity !== undefined && patch.quantity !== line.quantity) ||
      (patch.presentationId !== undefined &&
        patch.presentationId !== line.presentationId) ||
      // Leaving the field only tidies the code.
      (patch.lotCode !== undefined &&
        normalizeLotCode(patch.lotCode) !== normalizeLotCode(line.lotCode))
    if (!changed) return
    setSplitDone('')
    setLotSplit((current) => (current?.lineKey === key ? null : current))
  }

  const patchLine = (key: string, patch: Partial<DraftLine>) => {
    settleSplit(key, patch)
    edit((current) => ({
      ...current,
      lines: current.lines.map((l) =>
        l.key === key ? { ...l, ...patch } : l,
      ),
    }))
    setErrors((prev) => {
      if (!prev.lines[key]) return prev
      const lines = { ...prev.lines }
      delete lines[key]
      return { ...prev, lines }
    })
    const notice = submission.notice
    if (notice?.kind === 'lot_conflict' && notice.lineKey === key) {
      submission.setNotice(null)
    }
  }

  const appendLine = (line: DraftLine) => {
    if (submission.isBusy()) return false
    if (getDraft().lines.length >= MAX_LINES) {
      setErrors((prev) => ({
        ...prev,
        header: {
          ...prev.header,
          lines: `Una compra admite máximo ${MAX_LINES} líneas.`,
        },
      }))
      return false
    }
    edit((current) => ({ ...current, lines: [...current.lines, line] }))
    setErrors((prev) => ({
      ...prev,
      header: { ...prev.header, lines: undefined },
    }))
    return true
  }

  /** From the search: finishes a pending line before starting another. */
  const pick = (found: LookupResult) => {
    setScanNotice(null)
    const pending = getDraft().lines.find(
      (l) =>
        l.presentationId === found.presentation_id &&
        (!l.quantity || !l.cost),
    )
    if (pending) {
      focusLine(pending.key)
      return
    }
    const line = lineFromLookup(found)
    if (appendLine(line)) {
      setLotSplit(null)
      focusLine(line.key)
    }
  }

  /** From a scan: every read of a presentation counts one more. */
  const count = (found: LookupResult) => {
    // The lookup may answer after the user started posting.
    if (submission.isBusy()) {
      setScanNotice({ kind: 'busy' })
      return
    }
    if (!found.product_is_active || !found.presentation_is_active) {
      setScanNotice({
        kind: 'inactive',
        name: `${found.product_name} (${found.presentation_name})`,
      })
      return
    }
    setScanNotice(null)
    setSplitDone('')
    const existing = getDraft().lines.findLast(
      (l) => l.presentationId === found.presentation_id,
    )
    const line = existing
      ? { ...existing, quantity: incrementQuantity(existing.quantity) }
      : lineFromLookup(found, '1')
    if (existing) patchLine(line.key, { quantity: line.quantity })
    else if (!appendLine(line)) return
    setLotSplit(
      existing?.requiresLot && normalizeLotCode(existing.lotCode)
        ? { lineKey: existing.key, previousQuantity: existing.quantity }
        : null,
    )

    setAnnouncement(
      `${line.productName}, ${line.presentationName}, cantidad ${formatDecimalInput(line.quantity)}`,
    )
    requestAnimationFrame(() =>
      inRoot(`[data-line="${line.key}"]`)?.animate(
        [
          { backgroundColor: 'var(--monte-tint)' },
          { backgroundColor: 'transparent' },
        ],
        { duration: 600, easing: 'ease-out' },
      ),
    )
  }

  /** The box just scanned belongs to another lot: give it its own line. */
  const splitLot = () => {
    if (!lotSplit || submission.isBusy()) return
    const { lines } = getDraft()
    const result = splitLotLine(lines, lotSplit)
    if (!result) return
    // Before taking the unit out of its line, so it is never lost.
    if (lines.length >= MAX_LINES) {
      appendLine(result.added)
      return
    }
    edit((current) => ({ ...current, lines: result.lines }))
    setLotSplit(null)
    const message = `1 ${result.added.presentationName} pasó a una línea nueva. Escribe el lote.`
    setAnnouncement(message)
    setSplitDone(message)
    focusLine(result.added.key, 'lotCode')
  }

  const handleScan = async (code: string) => {
    searchRef.current?.close()
    if (submission.isBusy()) {
      setScanNotice({ kind: 'busy' })
      return
    }
    try {
      const found = await lookupBarcode(code)
      if (found) count(found)
      else setScanNotice({ kind: 'unknown', code })
    } catch (err) {
      checkError(err)
      setScanNotice({ kind: 'failed', code })
      setAnnouncement('No pudimos consultar el código escaneado.')
    }
  }

  const overlayOpen =
    drawer.open || supplierDialog.open || confirmDiscard !== null
  useScanQueue({ enabled: !overlayOpen, onScan: handleScan })

  const changePresentation = (key: string, presentationId: string) => {
    const line = getDraft().lines.find((l) => l.key === key)
    const next = line
      ? products
          .get(line.productId)
          ?.presentations.find((p) => p.id === presentationId)
      : undefined
    if (!next) return
    patchLine(key, {
      presentationId,
      presentationName: next.name,
      conversionFactor: next.conversion_factor,
      taxType: next.tax_type,
      taxRate: formatDecimalInput(next.tax_rate),
      cost: '',
    })
  }

  /** A lot already registered keeps its expiry date. */
  const fillExpiry = async (line: DraftLine) => {
    const current = getDraft().lines.find((l) => l.key === line.key)
    const code = current && normalizeLotCode(current.lotCode)
    if (!code) return
    patchLine(line.key, { lotCode: code })
    try {
      const { batches } = await queryClient.fetchQuery({
        queryKey: ['product-batches', line.productId],
        queryFn: () => getProductBatches(line.productId),
      })
      const known = batches?.find((b) => b.lot_code === code)?.expires_on
      const still = getDraft().lines.find((l) => l.key === line.key)
      if (known && still?.lotCode === code) {
        patchLine(line.key, { expiresOn: known })
      }
    } catch {
      // Only a convenience: the server still rejects a contradicting date.
    }
  }

  /** Rereads what the catalog says about each line. */
  const refreshProducts = async () => {
    const fresh = new Map<string, ProductDetail>()
    await Promise.allSettled(
      [...new Set(getDraft().lines.map((l) => l.productId))].map(async (id) => {
        const product = await queryClient.fetchQuery({
          queryKey: productKey(id),
          queryFn: () => getProduct(id),
          staleTime: 0,
        })
        fresh.set(id, product)
      }),
    )
    update((current) => ({
      ...current,
      lines: current.lines.map((line) => {
        const product = fresh.get(line.productId)
        const presentation = product?.presentations.find(
          (p) => p.id === line.presentationId,
        )
        if (!product || !presentation) return line
        return {
          ...line,
          productName: product.name,
          requiresLot: product.requires_lot,
          presentationName: presentation.name,
          conversionFactor: presentation.conversion_factor,
        }
      }),
    }))
  }

  const loadProducts = async (ids: string[]) => {
    // Not fetchQuery: it would pause instead of failing while offline.
    const loaded = await Promise.all(ids.map((id) => getProduct(id)))
    for (const product of loaded) {
      queryClient.setQueryData(productKey(product.id), product)
    }
    return new Map(loaded.map((product) => [product.id, product]))
  }

  const submission = usePurchaseSubmission({
    store,
    onErrors: showErrors,
    refreshProducts,
    loadProducts,
  })
  // `?producto=` adds that product once, then leaves the address.
  const [params, setParams] = useSearchParams()
  const linked = params.get('producto')
  const [linkNotice, setLinkNotice] = useState<string | null>(null)
  const { showSuccess } = useKipuToast()
  const handledLink = useRef<string | null>(null)

  const addLinkedProduct = async (productId: string) => {
    const refusal = () => {
      const plan = planProductLink(getDraft(), productId)
      if (plan === 'unconfirmed') {
        setLinkNotice(
          'No agregamos el producto: primero confirma la compra pendiente con Registrar compra o descártala.',
        )
      } else if (plan === 'duplicate') {
        showSuccess('Ese producto ya está en la compra.')
      } else if (plan === 'full') {
        setLinkNotice(
          `No agregamos el producto: una compra admite máximo ${MAX_LINES} líneas.`,
        )
      }
      return plan !== 'append'
    }
    if (refusal()) return
    try {
      const product = await queryClient.fetchQuery({
        queryKey: productKey(productId),
        queryFn: () => getProduct(productId),
        staleTime: 0,
      })
      // The draft may have changed while the product loaded.
      if (refusal()) return
      const line = lineFromProduct(product)
      if (!line) {
        setLinkNotice(purchaseRefusal(product))
      } else if (appendLine(line)) {
        setAnnouncement(`${line.productName} agregado a la compra.`)
        focusLine(line.key)
      }
    } catch (err) {
      checkError(err as Error)
      setLinkNotice(
        'No pudimos agregar el producto. Búscalo para sumarlo a la compra.',
      )
    }
  }

  useEffect(() => {
    if (!linked) handledLink.current = null
    if (!linked || handledLink.current === linked) return
    handledLink.current = linked
    const next = new URLSearchParams(params)
    next.delete('producto')
    setParams(next, { replace: true })
    if (isValidUuid(linked)) queueMicrotask(() => void addLinkedProduct(linked))
  })

  const { notice, isSubmitting, isChecking } = submission
  const busy = isSubmitting || isChecking
  const unconfirmed = draft.unconfirmed && !isSubmitting
  const footerNotice =
    notice && notice.kind !== 'duplicate_invoice' ? notice : null

  const invoice = draft.invoiceNumber.trim()
  const typedInvoice = useDebouncedValue(invoice, 400)
  const { data: alreadyReceived } = useQuery({
    queryKey: ['purchases', 'by-invoice', draft.supplierId, typedInvoice],
    queryFn: () => findReceivedPurchase(draft.supplierId, typedInvoice),
    enabled: Boolean(draft.supplierId && typedInvoice),
    placeholderData: undefined,
    retry: false,
  })
  const repeated =
    alreadyReceived &&
    typedInvoice === invoice &&
    alreadyReceived.id !== draft.id
      ? alreadyReceived
      : null

  const unsaved = hasUnsavedData(draft)
  useEffect(() => {
    if (!unsaved) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [unsaved])

  const submitRef = useRef(submission.submit)
  const splitRef = useRef(splitLot)
  useEffect(() => {
    submitRef.current = submission.submit
    splitRef.current = splitLot
  })
  useEffect(() => {
    const onKey = (event: globalThis.KeyboardEvent) => {
      if (overlayOpen) return
      if (event.key === 'F2') {
        event.preventDefault()
        searchRef.current?.focus()
      } else if (
        event.code === 'KeyL' &&
        event.altKey &&
        !event.ctrlKey &&
        !event.metaKey &&
        !event.repeat
      ) {
        event.preventDefault()
        splitRef.current()
      } else if (
        event.key === 'Enter' &&
        (event.ctrlKey || event.metaKey) &&
        !event.repeat
      ) {
        event.preventDefault()
        void submitRef.current()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [overlayOpen])

  const advance = (event: KeyboardEvent) => {
    if (event.key !== 'Enter' || event.ctrlKey || event.metaKey) return
    const target = event.target as HTMLElement
    const field = target.dataset.field
    const line = target.closest<HTMLElement>('[data-line]')
    if (!field || !line) return
    event.preventDefault()
    const next = FIELD_ORDER.slice(FIELD_ORDER.indexOf(field) + 1)
      .map((name) => line.querySelector<HTMLElement>(`[data-field="${name}"]`))
      .find(Boolean)
    if (next) next.focus()
    else searchRef.current?.focus()
  }

  const discard = () => {
    edit(() => emptyDraft(today))
    setLotSplit(null)
    setSplitDone('')
    setErrors(NO_ERRORS)
    setScanNotice(null)
    submission.setNotice(null)
    setConfirmDiscard(null)
  }

  const verifyThenDiscard = async () => {
    const outcome = await submission.checkUnconfirmed()
    if (outcome === 'absent') setConfirmDiscard('safe')
    else if (outcome === 'unreachable') setConfirmDiscard('unverified')
    else if (outcome === 'found') setConfirmDiscard(null)
  }

  const requestDiscard = () => {
    if (draft.unconfirmed) void verifyThenDiscard()
    else if (draft.lines.length) setConfirmDiscard('safe')
    else discard()
  }

  const totals = draftTotals(draft)
  const overrides = draft.lines.filter((l) =>
    isTaxOverride(l, draft.costsIncludeTax),
  ).length
  const invoiceError =
    errors.header.invoice ??
    (repeated ? `Este proveedor ya tiene la factura ${invoice}` : undefined)

  return (
    <div
      ref={rootRef}
      onKeyDown={advance}
      className="flex min-h-[calc(100dvh-3.5rem-var(--bottom-nav))] flex-col"
    >
      <div className="mx-auto flex w-full max-w-[1240px] flex-1 flex-col gap-4 px-3 py-4 sm:px-5">
        <div className="flex flex-col items-start gap-1">
          <Link
            to="/compras"
            className="-ml-1 inline-flex min-h-11 items-center gap-1 rounded px-1 text-sm font-semibold text-monte hover:underline"
          >
            <ChevronLeftIcon className="size-4" aria-hidden="true" />
            Volver
          </Link>
          <h1 className="text-xl font-extrabold tracking-tight">
            Nueva compra
          </h1>
        </div>

        <div
          inert={busy}
          className="grid items-start gap-3 rounded-xl border border-border bg-card p-3 sm:grid-cols-[minmax(0,1fr)_14rem_11rem]"
        >
          <div className="flex min-w-0 flex-col gap-1">
            <label htmlFor="purchase-supplier" className="text-xs font-semibold">
              Proveedor
            </label>
            <SupplierCombobox
              id="purchase-supplier"
              activeOnly
              placeholder="Buscar proveedor…"
              invalid={Boolean(errors.header.supplier)}
              describedBy="purchase-supplier-hint"
              value={
                draft.supplierId
                  ? { id: draft.supplierId, name: draft.supplierName }
                  : null
              }
              onChange={(s) =>
                patchHeader(
                  { supplierId: s?.id ?? '', supplierName: s?.name ?? '' },
                  'supplier',
                )
              }
              onCreate={
                canManage
                  ? (name) =>
                      setSupplierDialog({
                        open: true,
                        supplierId: null,
                        initialName: name,
                      })
                  : undefined
              }
            />
            <p id="purchase-supplier-hint" className="text-xs empty:hidden">
              {errors.header.supplier ? (
                <span className="text-destructive">
                  {errors.header.supplier}
                </span>
              ) : canManage ? null : (
                <span className="text-muted-foreground">
                  ¿No está? Pídele al propietario o administrador que lo cree.
                </span>
              )}
            </p>
          </div>
          <div className="flex min-w-0 flex-col gap-1">
            <label htmlFor="purchase-invoice" className="text-xs font-semibold">
              N.º de factura
            </label>
            <Input
              id="purchase-invoice"
              autoComplete="off"
              spellCheck={false}
              maxLength={64}
              value={draft.invoiceNumber}
              onChange={(e) =>
                patchHeader({ invoiceNumber: e.target.value }, 'invoice')
              }
              aria-invalid={Boolean(invoiceError)}
              aria-describedby="purchase-invoice-hint"
              className="h-10 font-mono max-md:h-11"
            />
            <div
              id="purchase-invoice-hint"
              aria-live="polite"
              className="text-xs text-destructive empty:hidden"
            >
              {invoiceError && <p>{invoiceError}</p>}
              {(repeated || notice?.kind === 'duplicate_invoice') && (
                <ViewPurchaseLink
                  id={repeated?.id}
                  supplierId={draft.supplierId}
                  invoice={invoice}
                />
              )}
            </div>
          </div>
          <div className="flex min-w-0 flex-col gap-1">
            <label htmlFor="purchase-date" className="text-xs font-semibold">
              Fecha
            </label>
            <Input
              id="purchase-date"
              type="date"
              max={today}
              value={draft.purchasedOn}
              onChange={(e) =>
                patchHeader({ purchasedOn: e.target.value }, 'date')
              }
              aria-invalid={Boolean(errors.header.date)}
              aria-describedby="purchase-date-error"
              className="h-10 tabular-nums max-md:h-11"
            />
            <p
              id="purchase-date-error"
              className="text-xs text-destructive empty:hidden"
            >
              {errors.header.date}
            </p>
          </div>
        </div>

        <div inert={busy} className="flex flex-wrap items-center gap-3">
          <ProductSearch ref={searchRef} onPick={pick} />
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm font-semibold">Costos</span>
            <ToggleGroup
              aria-label="Los costos vienen"
              value={[draft.costsIncludeTax ? 'con' : 'sin']}
              onValueChange={(values) => {
                if (values[0]) {
                  patchDraft({ costsIncludeTax: values[0] === 'con' })
                }
              }}
              spacing={1}
            >
              <ToggleGroupItem value="sin" className="h-11">
                Sin IVA
              </ToggleGroupItem>
              <ToggleGroupItem value="con" className="h-11">
                Con IVA
              </ToggleGroupItem>
            </ToggleGroup>
            <HelpNotePopover title="¿Con o sin IVA?">
              Si la factura suma el IVA al final, elige Sin IVA. Si cada costo
              ya lo trae, elige Con IVA.
            </HelpNotePopover>
            {overrides > 0 && (
              <span className="flex items-center gap-2 text-xs text-maiz-ink">
                {overrides === 1
                  ? '1 línea distinta'
                  : `${overrides} líneas distintas`}
                <Button
                  variant="outline"
                  className="h-11"
                  onClick={() =>
                    edit((current) => ({
                      ...current,
                      lines: current.lines.map((l) => ({
                        ...l,
                        includesTax: null,
                      })),
                    }))
                  }
                >
                  Igualar
                </Button>
              </span>
            )}
          </div>
        </div>

        {linkNotice && (
          <div
            role="alert"
            className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-paper-note px-3 py-2 text-sm"
          >
            <p className="min-w-0 break-words">{linkNotice}</p>
            <Button
              variant="ghost"
              className="h-11"
              onClick={() => setLinkNotice(null)}
            >
              Cerrar
            </Button>
          </div>
        )}

        {scanNotice && (scanNotice.kind !== 'busy' || busy) && (
          <div
            role="alert"
            className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-paper-note px-3 py-2 text-sm"
          >
            <p className="min-w-0 break-words">
              {scanNotice.kind === 'unknown' && (
                <>
                  El código{' '}
                  <span className="font-mono">{scanNotice.code}</span> no está en
                  tu catálogo.
                </>
              )}
              {scanNotice.kind === 'failed' && (
                <>
                  No pudimos consultar el código{' '}
                  <span className="font-mono">{scanNotice.code}</span>. Vuelve a
                  escanearlo.
                </>
              )}
              {scanNotice.kind === 'inactive' &&
                `${scanNotice.name} está inactivo y no se agregó.`}
              {scanNotice.kind === 'busy' &&
                'Espera a que termine el registro antes de escanear.'}
            </p>
            <span className="flex gap-2">
              {scanNotice.kind === 'unknown' && canManage && (
                <Button
                  className="h-11"
                  onClick={() =>
                    setDrawer({
                      open: true,
                      mode: 'create',
                      initialBarcode: scanNotice.code,
                    })
                  }
                >
                  Crear producto
                </Button>
              )}
              <Button
                variant="ghost"
                className="h-11"
                onClick={() => setScanNotice(null)}
              >
                Cerrar
              </Button>
            </span>
          </div>
        )}

        <div inert={busy}>
          {draft.lines.length > 0 ? (
            <PurchaseLines
              lines={draft.lines}
              costsIncludeTax={draft.costsIncludeTax}
              errors={errors.lines}
              products={products}
              today={today}
              compact={compact}
              expandedKey={expandedKey}
              onExpand={setExpandedKey}
              onPatch={patchLine}
              onPresentation={changePresentation}
              onLotBlur={(line) => void fillExpiry(line)}
              splitKey={lotSplit?.lineKey ?? null}
              onSplit={splitLot}
              onRemove={(key) => {
                if (lotSplit?.lineKey === key) setLotSplit(null)
                setSplitDone('')
                edit((current) => ({
                  ...current,
                  lines: current.lines.filter((l) => l.key !== key),
                }))
                if (
                  notice?.kind === 'lot_conflict' &&
                  notice.lineKey === key
                ) {
                  submission.setNotice(null)
                }
                searchRef.current?.focus()
              }}
            />
          ) : (
            <p className="rounded-xl border border-dashed border-border-strong/50 px-4 py-10 text-center text-sm text-muted-foreground">
              Busca un producto o pasa su código por el lector.
            </p>
          )}
        </div>
        {errors.header.lines && (
          <p role="alert" className="text-sm text-destructive">
            {errors.header.lines}
          </p>
        )}
        {splitDone && (
          <p
            aria-hidden="true"
            className="self-start rounded-lg bg-monte-tint px-3 py-2 text-sm text-monte"
          >
            {splitDone}
          </p>
        )}
        <p aria-live="polite" className="sr-only">
          {announcement}
        </p>
      </div>

      <div className="sticky bottom-(--bottom-nav) z-20 border-t border-border bg-card">
        <div className="mx-auto flex w-full max-w-[1240px] flex-col gap-2 px-3 py-3 sm:px-5">
          {(footerNotice || unconfirmed) && (
            <div
              role="alert"
              className="flex flex-wrap items-center gap-3 rounded-lg bg-destructive-tint px-3 py-2 text-sm"
            >
              <div className="min-w-0 break-words">
                {unconfirmed && (
                  <p>
                    No pudimos confirmar si quedó registrada. Reintenta: no se
                    duplicará.
                  </p>
                )}
                {footerNotice?.kind === 'message' && <p>{footerNotice.text}</p>}
                {footerNotice?.kind === 'lot_conflict' && (
                  <p>
                    {`El lote ${footerNotice.lotCode} ya está registrado con vencimiento ${formatShortDate(footerNotice.expiresOn)}`}
                  </p>
                )}
              </div>
              {footerNotice?.kind === 'lot_conflict' && (
                <Button
                  variant="outline"
                  className="h-11"
                  disabled={busy}
                  onClick={() => {
                    patchLine(footerNotice.lineKey, {
                      expiresOn: footerNotice.expiresOn,
                    })
                    focusLine(footerNotice.lineKey, 'expiresOn')
                  }}
                >
                  Usar esa fecha
                </Button>
              )}
            </div>
          )}
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
            <dl className="flex flex-wrap items-baseline gap-x-5 gap-y-1 text-sm tabular-nums">
              {[
                ['Subtotal', totals.subtotalCents] as const,
                ['IVA', totals.ivaCents] as const,
                ...(totals.incCents > 0n
                  ? [['Impoconsumo', totals.incCents] as const]
                  : []),
              ].map(([label, cents]) => (
                <div key={label} className="flex gap-1.5">
                  <dt className="text-muted-foreground">{label}</dt>
                  <dd className="font-medium">{formatCopBigInt(cents)}</dd>
                </div>
              ))}
              <div className="flex items-baseline gap-1.5">
                <dt className="font-bold">Total</dt>
                <dd className="text-xl font-extrabold tracking-tight">
                  {formatCopBigInt(totals.totalCents)}
                </dd>
              </div>
            </dl>
            <div className="ml-auto flex gap-2">
              <Button
                variant="ghost"
                className="h-11"
                disabled={busy}
                onClick={requestDiscard}
              >
                {isChecking && <Spinner data-icon="inline-start" />}
                Descartar
              </Button>
              <Button
                className="h-11 px-4"
                disabled={busy}
                onClick={() => void submission.submit()}
              >
                {isSubmitting && <Spinner data-icon="inline-start" />}
                Registrar compra
              </Button>
            </div>
          </div>
        </div>
      </div>

      <AlertDialog
        open={confirmDiscard !== null}
        onOpenChange={(open) => {
          if (!open) setConfirmDiscard(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {confirmDiscard === 'unverified'
                ? 'Esta compra puede estar ya guardada'
                : '¿Descartar esta compra?'}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {confirmDiscard === 'unverified'
                ? 'No pudimos verificar si ya entró a tu inventario. Si la descartas y la registras de nuevo, puede quedar duplicada.'
                : 'Se borra todo lo que escribiste. No se puede deshacer.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Seguir editando</AlertDialogCancel>
            {confirmDiscard === 'unverified' && (
              <Button
                variant="outline"
                disabled={isChecking}
                onClick={() => void verifyThenDiscard()}
              >
                {isChecking && <Spinner data-icon="inline-start" />}
                Verificar estado
              </Button>
            )}
            <AlertDialogAction
              variant="destructive"
              disabled={isChecking}
              onClick={discard}
            >
              {confirmDiscard === 'unverified'
                ? 'Descartar de todas formas'
                : 'Descartar compra'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <SupplierFormDialog
        state={supplierDialog}
        onClose={() => setSupplierDialog({ open: false })}
        onSaved={(s) =>
          patchHeader({ supplierId: s.id, supplierName: s.name }, 'supplier')
        }
      />

      <ProductDrawer
        state={drawer}
        categories={categories.data ?? []}
        canEdit={canManage}
        onClose={() => setDrawer({ open: false })}
        onChangeState={setDrawer}
        onMutated={async () => {
          void queryClient.invalidateQueries({ queryKey: ['catalog-search'] })
          void queryClient.invalidateQueries({
            queryKey: ['purchase-product'],
          })
          if (scanNotice?.kind !== 'unknown') return
          const found = await lookupBarcode(scanNotice.code).catch(() => null)
          if (found) count(found)
        }}
      />
    </div>
  )
}

/** Opens the received purchase that already carries the invoice number. */
function ViewPurchaseLink({
  id,
  supplierId,
  invoice,
}: {
  id?: string
  supplierId: string
  invoice: string
}) {
  const { data } = useQuery({
    queryKey: ['purchases', 'by-invoice', supplierId, invoice],
    queryFn: () => findReceivedPurchase(supplierId, invoice),
    enabled: !id && Boolean(supplierId && invoice),
    placeholderData: undefined,
    retry: false,
  })
  const target = id ?? data?.id
  if (!target) return null
  return (
    <Link
      to={`/compras?compra=${target}`}
      className="inline-flex min-h-11 items-center font-semibold text-monte underline underline-offset-4"
    >
      Ver compra
    </Link>
  )
}
