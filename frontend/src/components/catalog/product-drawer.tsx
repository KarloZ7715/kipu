import {
  useCreate,
  useDelete,
  useGetIdentity,
  useInvalidate,
  useOne,
  useOnError,
  useUpdate,
} from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangleIcon,
  ArrowLeftIcon,
  ArrowRightIcon,
  BarcodeIcon,
  ChevronDownIcon,
  HistoryIcon,
  LockIcon,
  PlusIcon,
  Trash2Icon,
} from 'lucide-react'
import { type FormEvent, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { AdjustStockDialog } from '@/components/inventory/adjust-stock-dialog'
import { LotActivationView } from '@/components/inventory/lot-activation-view'
import { ProductLotsView } from '@/components/inventory/product-lots-view'
import { PresentationCord } from '@/components/brand/kipu-svgs'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import {
  BASE_UNIT_OPTIONS,
  type BaseUnit,
  calculateTaxBreakdown,
  computeUnitPriceCents,
  defaultTaxRateForType,
  formatCop,
  formatCopInput,
  formatDecimalInput,
  formatFactor,
  getBaseUnitShortLabel,
  getTaxTypeMeta,
  normalizeDecimalString,
  normalizeRateString,
  parseCopInputToCents,
  parseDecimalToMilli,
  TAX_TYPE_OPTIONS,
  type TaxType,
  taxTypeAllowsIncludesTax,
} from '@/lib/money'
import { parseQtyToMilli } from '@/lib/kardex'
import { hasLotsModule, splitLots } from '@/lib/lots'
import { formatMilli } from '@/lib/stock'
import {
  type CreateDefaults,
  INITIAL_CREATE_DEFAULTS,
  nextCreateDefaults,
} from '@/lib/product-defaults'
import {
  type Category,
  createPresentation,
  deletePresentation,
  isConflictError,
  type LookupResult,
  lookupBarcode,
  mapCatalogErrorMessage,
  type Presentation,
  type ProductDetail,
  updatePresentation,
} from '@/providers/data-provider'
import type { Principal } from '@/providers/auth-provider'
import { getProductBatches } from '@/providers/inventory-provider'

export type ProductDrawerState =
  | { open: false }
  | {
      open: true
      mode: 'create'
      initialName?: string
      initialBarcode?: string
    }
  | {
      open: true
      mode: 'edit'
      productId: string
    }
  | {
      open: true
      mode: 'presentation'
      productId: string
      presentation: Presentation | null
    }
  | {
      open: true
      mode: 'lots'
      productId: string
    }

type NegativeStockOption = 'inherit' | 'allow' | 'disallow'

const NEGATIVE_STOCK_ITEMS: ReadonlyArray<{
  value: NegativeStockOption
  label: string
}> = [
  { value: 'inherit', label: 'Política del negocio' },
  { value: 'allow', label: 'Permitir sin stock' },
  { value: 'disallow', label: 'Bloquear sin stock' },
]

function boolToNegStock(val: boolean | null | undefined): NegativeStockOption {
  if (val === true) return 'allow'
  if (val === false) return 'disallow'
  return 'inherit'
}

function negStockToBool(val: NegativeStockOption): boolean | null {
  if (val === 'allow') return true
  if (val === 'disallow') return false
  return null
}

function TaxBreakdownCard({
  priceInput,
  taxType,
  taxRate,
  priceIncludesTax,
}: {
  priceInput: string
  taxType: TaxType
  taxRate: string
  priceIncludesTax: boolean
}) {
  const cents = parseCopInputToCents(priceInput)
  const breakdown =
    cents !== null
      ? calculateTaxBreakdown(cents, taxType, taxRate, priceIncludesTax)
      : null

  if (!breakdown) return null

  const meta = getTaxTypeMeta(taxType)
  const showTaxLine = breakdown.effectiveRateBps > 0

  return (
    <div className="rounded-lg border border-border bg-background/70 px-3.5 py-2.5 text-xs">
      <div className="flex items-center justify-between text-muted-foreground">
        <span>Base gravable</span>
        <span className="font-semibold tabular-nums text-foreground">
          {formatCop(breakdown.baseCents)}
        </span>
      </div>
      {showTaxLine && (
        <div className="mt-1 flex items-center justify-between text-muted-foreground">
          <span>
            {meta.shortLabel} ({(breakdown.effectiveRateBps / 100).toFixed(2).replace('.00', '')}%)
          </span>
          <span className="font-semibold tabular-nums text-foreground">
            {formatCop(breakdown.taxCents)}
          </span>
        </div>
      )}
      <Separator className="my-1.5" />
      <div className="flex items-center justify-between font-bold text-foreground">
        <span>Precio al cliente</span>
        <span className="text-sm tabular-nums text-monte">
          {formatCop(breakdown.totalCents)}
        </span>
      </div>
      {showTaxLine && (
        <p className="mt-1 text-[11px] text-muted-foreground">
          Referencia para régimen responsable de IVA.
        </p>
      )}
    </div>
  )
}

function DuplicateBarcodeAlert({
  conflict,
  onNavigate,
}: {
  conflict: LookupResult
  onNavigate: (productId: string) => void
}) {
  return (
    <div
      role="alert"
      className="flex flex-col gap-2 rounded-lg border border-destructive/30 bg-destructive-tint p-3 text-xs text-foreground"
    >
      <div className="flex items-start gap-2">
        <AlertTriangleIcon className="mt-0.5 size-4 shrink-0 text-destructive" />
        <div className="flex flex-col gap-0.5">
          <p className="font-semibold text-destructive">
            Este código de barras ya está en uso
          </p>
          <p className="text-foreground/85">
            Pertenece a{' '}
            <strong className="font-semibold">{conflict.product_name}</strong> (
            {conflict.presentation_name}).
          </p>
        </div>
      </div>
      <div className="flex justify-end">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onNavigate(conflict.product_id)}
        >
          Ver ese producto
          <ArrowRightIcon data-icon="inline-end" />
        </Button>
      </div>
    </div>
  )
}

const DRAWER_WIDTH_STORAGE_KEY = 'kipu.catalog.drawerWidth'
const DEFAULT_DRAWER_WIDTH = 540
const MIN_DRAWER_WIDTH = 440
const MAX_DRAWER_WIDTH = 820

function loadDrawerWidth(): number {
  try {
    const raw = window.localStorage.getItem(DRAWER_WIDTH_STORAGE_KEY)
    const parsed = raw ? Number.parseInt(raw, 10) : NaN
    if (
      Number.isInteger(parsed) &&
      parsed >= MIN_DRAWER_WIDTH &&
      parsed <= MAX_DRAWER_WIDTH
    ) {
      return parsed
    }
  } catch {
    // Ignore storage access errors in restricted environments.
  }
  return DEFAULT_DRAWER_WIDTH
}

export function ProductDrawer({
  state,
  categories,
  canEdit,
  canViewKardex = false,
  onClose,
  onChangeState,
  onMutated,
}: {
  state: ProductDrawerState
  categories: Category[]
  canEdit: boolean
  canViewKardex?: boolean
  onClose: () => void
  onChangeState: (next: ProductDrawerState) => void
  onMutated: () => void | Promise<void>
}) {
  const refreshStock = useRefreshStock()
  // A minimum or an active flag changes what the stock alerts show.
  const mutated = async () => {
    refreshStock()
    await onMutated()
  }
  const [memory, setMemory] = useState<CreateDefaults>(
    INITIAL_CREATE_DEFAULTS,
  )
  const [drawerWidth, setDrawerWidth] = useState<number>(loadDrawerWidth)
  const [isResizing, setIsResizing] = useState(false)

  const handleResizeStart = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    const startX = event.clientX
    const startWidth = drawerWidth
    setIsResizing(true)

    const onMove = (moveEvent: PointerEvent) => {
      const maxAllowed = Math.min(
        MAX_DRAWER_WIDTH,
        Math.floor(window.innerWidth * 0.92),
      )
      const nextWidth = Math.min(
        maxAllowed,
        Math.max(MIN_DRAWER_WIDTH, startWidth + (startX - moveEvent.clientX)),
      )
      setDrawerWidth(nextWidth)
    }

    const onUp = (upEvent: PointerEvent) => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      setIsResizing(false)
      const maxAllowed = Math.min(
        MAX_DRAWER_WIDTH,
        Math.floor(window.innerWidth * 0.92),
      )
      const finalWidth = Math.min(
        maxAllowed,
        Math.max(MIN_DRAWER_WIDTH, startWidth + (startX - upEvent.clientX)),
      )
      try {
        window.localStorage.setItem(
          DRAWER_WIDTH_STORAGE_KEY,
          String(finalWidth),
        )
      } catch {
        // Ignore storage errors.
      }
    }

    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }

  const activeProductId =
    state.open && state.mode !== 'create' ? state.productId : undefined

  const {
    result: productDetail,
    query: {
      isLoading: isLoadingProduct,
      isError: isProductError,
      refetch: refetchProduct,
    },
  } = useOne<ProductDetail>({
    resource: 'products',
    id: activeProductId ?? '',
    queryOptions: {
      enabled: Boolean(activeProductId),
      placeholderData: undefined,
    },
  })

  const matchedProduct =
    activeProductId && productDetail?.id === activeProductId
      ? productDetail
      : undefined

  const categoryItems = useMemo(
    () => [
      { value: null as string | null, label: 'Sin categoría' },
      ...categories.map((c) => ({ value: c.id as string | null, label: c.name })),
    ],
    [categories],
  )

  const handleOpenChange = (open: boolean) => {
    if (!open) onClose()
  }

  return (
    <Sheet open={state.open} onOpenChange={handleOpenChange}>
      <SheetContent
        side="right"
        style={{ width: `min(${drawerWidth}px, 95vw)` }}
        className="w-full max-w-none gap-0 p-0"
      >
        {/* Left-edge drag handle to resize the right drawer */}
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label="Arrastrar para cambiar el ancho del panel"
          title="Arrastra para ajustar el ancho (doble clic para restablecer)"
          onPointerDown={handleResizeStart}
          onDoubleClick={() => {
            setDrawerWidth(DEFAULT_DRAWER_WIDTH)
            try {
              window.localStorage.removeItem(DRAWER_WIDTH_STORAGE_KEY)
            } catch {
              // Ignore storage errors.
            }
          }}
          className={
            isResizing
              ? 'absolute inset-y-0 -left-1 z-20 hidden w-2 cursor-col-resize bg-monte/35 sm:block'
              : 'absolute inset-y-0 -left-1 z-20 hidden w-2 cursor-col-resize transition-colors hover:bg-monte/25 sm:block'
          }
        />
        {state.open && state.mode === 'create' && (
          <CreateProductView
            initialName={state.initialName}
            initialBarcode={state.initialBarcode}
            defaults={memory}
            categoryItems={categoryItems}
            onRememberDefaults={setMemory}
            onOpenProduct={(productId) =>
              onChangeState({ open: true, mode: 'edit', productId })
            }
            onSaved={async () => {
              await mutated()
            }}
            onClose={onClose}
          />
        )}

        {state.open && state.mode === 'edit' && (
          <EditProductView
            key={
              matchedProduct
                ? `${matchedProduct.id}:${matchedProduct.updated_at}`
                : state.productId
            }
            product={matchedProduct}
            isLoading={isLoadingProduct || (!matchedProduct && !isProductError)}
            isError={isProductError}
            onRetry={() => {
              void refetchProduct()
            }}
            canEdit={canEdit}
            canViewKardex={canViewKardex}
            onClose={onClose}
            categoryItems={categoryItems}
            onEditPresentation={(presentation) =>
              onChangeState({
                open: true,
                mode: 'presentation',
                productId: state.productId,
                presentation,
              })
            }
            onSaved={async () => {
              await refetchProduct()
              await mutated()
            }}
            onDeleted={async () => {
              await mutated()
              onClose()
            }}
            onOpenLots={() =>
              onChangeState({
                open: true,
                mode: 'lots',
                productId: state.productId,
              })
            }
          />
        )}

        {state.open &&
          state.mode === 'lots' &&
          (!matchedProduct ? (
            <div className="flex flex-col gap-4 p-5">
              <SheetHeader className="sr-only">
                <SheetTitle>Cargando producto</SheetTitle>
                <SheetDescription>Cargando los lotes</SheetDescription>
              </SheetHeader>
              <Skeleton className="h-6 w-48" />
              <Skeleton className="h-32 w-full" />
            </div>
          ) : matchedProduct.requires_lot ? (
            <ProductLotsView
              key={state.productId}
              productId={state.productId}
              onBack={() =>
                onChangeState({
                  open: true,
                  mode: 'edit',
                  productId: state.productId,
                })
              }
              onNavigate={onClose}
              onTurnedOff={() => {
                onChangeState({
                  open: true,
                  mode: 'edit',
                  productId: state.productId,
                })
                void refetchProduct().then(() => mutated())
              }}
            />
          ) : (
            <LotActivationView
              key={state.productId}
              product={matchedProduct}
              onBack={() =>
                onChangeState({
                  open: true,
                  mode: 'edit',
                  productId: state.productId,
                })
              }
              onNavigate={onClose}
              onActivated={() => {
                void refetchProduct().then(() => mutated())
              }}
            />
          ))}

        {state.open && state.mode === 'presentation' && (
          <PresentationFormView
            key={state.presentation?.id ?? `new-${state.productId}`}
            product={matchedProduct}
            presentation={state.presentation}
            canEdit={canEdit}
            onBack={() =>
              onChangeState({
                open: true,
                mode: 'edit',
                productId: state.productId,
              })
            }
            onOpenProduct={(productId) =>
              onChangeState({ open: true, mode: 'edit', productId })
            }
            onSaved={async () => {
              await refetchProduct()
              await mutated()
              onChangeState({
                open: true,
                mode: 'edit',
                productId: state.productId,
              })
            }}
          />
        )}
      </SheetContent>
    </Sheet>
  )
}

/* ==========================================================================
   1. Atomic Create Product View (POST /products with optional presentation)
   ========================================================================== */
function CreateProductView({
  initialName,
  initialBarcode,
  defaults,
  categoryItems,
  onRememberDefaults,
  onOpenProduct,
  onSaved,
  onClose,
}: {
  initialName?: string
  initialBarcode?: string
  defaults: CreateDefaults
  categoryItems: Array<{ value: string | null; label: string }>
  onRememberDefaults: (next: CreateDefaults) => void
  onOpenProduct: (productId: string) => void
  onSaved: () => Promise<void>
  onClose: () => void
}) {
  const { mutateAsync: createProduct, mutation } = useCreate<ProductDetail>()
  const { showSuccess, showError } = useKipuToast()

  const [name, setName] = useState(initialName ?? '')
  const [categoryId, setCategoryId] = useState<string | null>(
    defaults.categoryId,
  )
  const [baseUnit, setBaseUnit] = useState<BaseUnit>(defaults.baseUnit)
  const [moreOpen, setMoreOpen] = useState(false)
  const [minStock, setMinStock] = useState('0')
  const [negStock, setNegStock] = useState<NegativeStockOption>('inherit')
  // Kept by "Guardar y crear otro": the switches stay in sight.
  const [requiresLot, setRequiresLot] = useState(false)
  const [isMedicine, setIsMedicine] = useState(false)
  const { data: user } = useGetIdentity<Principal>()
  const lotsModule = hasLotsModule(user)
  const tracksLots = lotsModule && requiresLot

  // Initial presentation fields
  const [presName, setPresName] = useState('Unidad')
  const [factor, setFactor] = useState('1')
  const [barcode, setBarcode] = useState(initialBarcode ?? '')
  const [priceInput, setPriceInput] = useState('')
  const [taxType, setTaxType] = useState<TaxType>(defaults.taxType)
  const [taxRate, setTaxRate] = useState(defaults.taxRate)
  const [priceIncludesTax, setPriceIncludesTax] = useState(
    defaults.priceIncludesTax,
  )

  const [errors, setErrors] = useState<Record<string, string>>({})
  const [barcodeConflict, setBarcodeConflict] = useState<LookupResult | null>(
    null,
  )
  const [submitting, setSubmitting] = useState(false)

  const nameRef = useRef<HTMLInputElement>(null)
  const priceRef = useRef<HTMLInputElement>(null)
  const submittingRef = useRef(false)
  const mountedRef = useRef(true)
  const lastPriceKeyRef = useRef(0)
  const rapidPriceDigitsRef = useRef(0)

  useEffect(() => {
    mountedRef.current = true
    requestAnimationFrame(() => nameRef.current?.focus())
    return () => {
      mountedRef.current = false
    }
  }, [])

  const handleTaxTypeChange = (next: TaxType) => {
    setTaxType(next)
    setTaxRate(defaultTaxRateForType(next))
    if (!taxTypeAllowsIncludesTax(next)) {
      setPriceIncludesTax(true)
    }
  }

  const validateAndSubmit = async (createAnother: boolean) => {
    if (submittingRef.current) return
    const nextErrors: Record<string, string> = {}
    const trimmedName = name.trim()
    if (!trimmedName) {
      nextErrors.name = 'Ingresa el nombre del producto.'
    }

    const normalizedMinStock = normalizeDecimalString(minStock || '0')
    if (normalizedMinStock === null) {
      nextErrors.minStock = 'Sin puntos para miles; usa coma para decimales (ej. 10 o 0,5).'
    }

    const trimmedPresName = presName.trim()
    const trimmedPrice = priceInput.trim()
    const trimmedBarcode = barcode.trim()
    const hasPresentationInput = Boolean(trimmedPrice || trimmedBarcode || trimmedPresName)

    let normalizedFactor = '1'
    let priceCents = 0
    let normalizedRate = defaultTaxRateForType(taxType)

    if (hasPresentationInput) {
      if (!trimmedPresName) {
        nextErrors.presName = 'Nombra la presentación (ej. Unidad, Caja × 12).'
      }
      const parsedFactor = normalizeDecimalString(factor)
      const factorMilli = parsedFactor
        ? parseDecimalToMilli(parsedFactor)
        : null
      if (!parsedFactor || factorMilli === null || factorMilli <= 0n) {
        nextErrors.factor =
          'Número mayor a 0 (sin puntos de miles; coma para decimales).'
      } else {
        normalizedFactor = parsedFactor
      }

      const parsedPrice = parseCopInputToCents(trimmedPrice)
      if (parsedPrice === null || parsedPrice < 0) {
        nextErrors.price =
          'Ingresa un precio válido en COP (usa puntos solo para miles).'
      } else {
        priceCents = parsedPrice
      }

      if (taxType === 'inc') {
        const rate = normalizeRateString(taxRate)
        if (!rate || rate === '0.00') {
          nextErrors.taxRate = 'Ingresa una tarifa INC mayor a 0%.'
        } else {
          normalizedRate = rate
        }
      }
    }

    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors)
      return
    }

    setErrors({})
    setBarcodeConflict(null)
    submittingRef.current = true
    setSubmitting(true)

    try {
      const payload = {
        name: trimmedName,
        base_unit: baseUnit,
        ...(categoryId ? { category_id: categoryId } : {}),
        min_stock: normalizedMinStock ?? '0',
        // Stock tracked by lot is never sold below zero.
        ...(negStock !== 'inherit' && !tracksLots
          ? { allow_negative_stock: negStock === 'allow' }
          : {}),
        ...(tracksLots
          ? { requires_lot: true, is_medicine: isMedicine }
          : {}),
        ...(hasPresentationInput
          ? {
              presentations: [
                {
                  name: trimmedPresName,
                  conversion_factor: normalizedFactor,
                  ...(trimmedBarcode ? { barcode: trimmedBarcode } : {}),
                  sale_price_cents: priceCents,
                  price_includes_tax: taxTypeAllowsIncludesTax(taxType)
                    ? priceIncludesTax
                    : true,
                  tax_type: taxType,
                  tax_rate: normalizedRate,
                },
              ],
            }
          : {}),
      }

      await createProduct({
        resource: 'products',
        values: payload,
      })

      onRememberDefaults(
        nextCreateDefaults({
          categoryId,
          baseUnit,
          taxType,
          taxRate: normalizedRate,
          priceIncludesTax,
        }),
      )

      await onSaved()
      showSuccess(`Producto "${trimmedName}" creado`)

      if (!mountedRef.current) return

      if (createAnother) {
        setName('')
        setBaseUnit('unit')
        setBarcode('')
        setPriceInput('')
        setPresName('Unidad')
        setFactor('1')
        setMinStock('0')
        setNegStock('inherit')
        setErrors({})
        setBarcodeConflict(null)
        requestAnimationFrame(() => nameRef.current?.focus())
      } else {
        onClose()
      }
    } catch (err) {
      const msg = mapCatalogErrorMessage(
        err,
        'No pudimos crear el producto. Revisa los datos e intenta de nuevo.',
      )
      if (!mountedRef.current) {
        showError(msg)
        return
      }
      if (isConflictError(err) && trimmedBarcode) {
        const existing = await lookupBarcode(trimmedBarcode).catch(() => null)
        if (mountedRef.current && existing) {
          setBarcodeConflict(existing)
          return
        }
      }
      showError(msg)
    } finally {
      submittingRef.current = false
      if (mountedRef.current) setSubmitting(false)
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    void validateAndSubmit(false)
  }

  const isBusy = submitting || mutation.isPending

  return (
    <form
      onSubmit={handleSubmit}
      onKeyDown={(e) => {
        if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && !e.repeat) {
          e.preventDefault()
          void validateAndSubmit(false)
        }
      }}
      className="flex h-full flex-col"
    >
      <SheetHeader className="border-b border-border bg-card px-5 py-4">
        <SheetTitle className="text-lg font-bold">Nuevo producto</SheetTitle>
        <SheetDescription>
          Crea el producto y su primera presentación en un solo paso.
        </SheetDescription>
      </SheetHeader>

      <div className="flex flex-1 flex-col gap-5 overflow-y-auto px-5 py-5">
        <FieldGroup>
          <Field data-invalid={Boolean(errors.name) || undefined}>
            <FieldLabel htmlFor="create-product-name">
              Nombre del producto
            </FieldLabel>
            <Input
              ref={nameRef}
              id="create-product-name"
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                if (errors.name) setErrors((prev) => ({ ...prev, name: '' }))
              }}
              aria-invalid={Boolean(errors.name)}
              placeholder="Ej. Arroz Diana 500 g, Café Sello Rojo..."
              autoComplete="off"
              required
            />
            {errors.name && <FieldError>{errors.name}</FieldError>}
          </Field>

          <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="create-product-category">
                Categoría
              </FieldLabel>
              <Select
                items={categoryItems}
                value={categoryId}
                onValueChange={(val) => setCategoryId(val)}
              >
                <SelectTrigger id="create-product-category" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  <SelectGroup>
                    {categoryItems.map((item) => (
                      <SelectItem
                        key={item.value ?? '__none__'}
                        value={item.value}
                      >
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </Field>

            <Field>
              <FieldLabel htmlFor="create-product-unit">
                <span>Unidad base</span>
                <HelpNotePopover title="¿En qué lo cuentas?">
                  Cómo llevas el inventario: unidades, kilos, litros o metros.
                  Luego decides cómo lo vendes.
                </HelpNotePopover>
              </FieldLabel>
              <Select
                items={BASE_UNIT_OPTIONS}
                value={baseUnit}
                onValueChange={(val) => {
                  if (val) setBaseUnit(val)
                }}
              >
                <SelectTrigger id="create-product-unit" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  <SelectGroup>
                    {BASE_UNIT_OPTIONS.map((opt) => (
                      <SelectItem key={opt.value} value={opt.value}>
                        {opt.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </Field>
          </div>

          {lotsModule && (
            <fieldset className="flex flex-col gap-3 rounded-lg border border-border bg-background/60 p-3.5">
              <legend className="sr-only">Lotes</legend>
              <p
                aria-hidden="true"
                className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase"
              >
                Lotes
              </p>
              <Field orientation="horizontal">
                <Switch
                  id="create-is-medicine"
                  checked={isMedicine}
                  onCheckedChange={(checked) => {
                    setIsMedicine(checked)
                    if (checked) setRequiresLot(true)
                  }}
                />
                <FieldLabel
                  htmlFor="create-is-medicine"
                  className="cursor-pointer font-normal"
                >
                  Es medicamento
                </FieldLabel>
              </Field>
              <div className="flex flex-col gap-1">
                <Field
                  orientation="horizontal"
                  data-disabled={isMedicine || undefined}
                >
                  <Switch
                    id="create-requires-lot"
                    checked={requiresLot}
                    disabled={isMedicine}
                    onCheckedChange={setRequiresLot}
                  />
                  <FieldLabel
                    htmlFor="create-requires-lot"
                    className="cursor-pointer font-normal"
                  >
                    Controlar por lote y vencimiento
                  </FieldLabel>
                  <HelpNotePopover title="¿Para qué sirve?">
                    Kipu vende primero lo que vence antes y no deja vender lo
                    vencido.
                  </HelpNotePopover>
                </Field>
                {isMedicine && (
                  <FieldDescription className="pl-11 text-xs">
                    Obligatorio para medicamentos.
                  </FieldDescription>
                )}
              </div>
            </fieldset>
          )}

          <Collapsible open={moreOpen} onOpenChange={setMoreOpen}>
            <CollapsibleTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="-ml-2 text-xs text-muted-foreground"
                />
              }
            >
              <ChevronDownIcon
                data-icon="inline-start"
                className={moreOpen ? 'rotate-180 transition-transform' : 'transition-transform'}
              />
              Más opciones de inventario
            </CollapsibleTrigger>
            <CollapsibleContent className="mt-3 rounded-lg border border-border bg-background/60 p-3.5">
              <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
                <Field data-invalid={Boolean(errors.minStock) || undefined}>
                  <FieldLabel htmlFor="create-min-stock">
                    <span>Stock mínimo ({getBaseUnitShortLabel(baseUnit)})</span>
                    <HelpNotePopover title="¿Cuándo te avisamos?">
                      Te avisamos cuando queden estas unidades o menos. En 0 no
                      genera alerta.
                    </HelpNotePopover>
                  </FieldLabel>
                  <Input
                    id="create-min-stock"
                    type="text"
                    inputMode="decimal"
                    value={minStock}
                    onChange={(e) => setMinStock(e.target.value)}
                    aria-invalid={Boolean(errors.minStock)}
                  />
                  {errors.minStock && (
                    <FieldError>{errors.minStock}</FieldError>
                  )}
                </Field>
                <Field>
                  <FieldLabel htmlFor="create-neg-stock">
                    <span>Venta sin stock</span>
                    <HelpNotePopover title="¿Vender si llega a 0?">
                      Define si caja puede seguir vendiendo este producto aunque
                      el inventario marque cero.
                    </HelpNotePopover>
                  </FieldLabel>
                  <Select
                    items={NEGATIVE_STOCK_ITEMS}
                    value={tracksLots ? 'disallow' : negStock}
                    disabled={tracksLots}
                    onValueChange={(val) => {
                      if (val) setNegStock(val)
                    }}
                  >
                    <SelectTrigger id="create-neg-stock" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent alignItemWithTrigger={false}>
                      <SelectGroup>
                        {NEGATIVE_STOCK_ITEMS.map((opt) => (
                          <SelectItem key={opt.value} value={opt.value}>
                            {opt.label}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                  {tracksLots && (
                    <FieldDescription className="text-xs">
                      Con lotes no se vende sin existencias.
                    </FieldDescription>
                  )}
                </Field>
              </div>
            </CollapsibleContent>
          </Collapsible>
        </FieldGroup>

        <Separator />

        {/* Initial presentation */}
        <div className="flex flex-col gap-4">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-bold text-foreground">
              Presentación inicial
            </h2>
            <HelpNotePopover title="¿Cómo lo vendes?">
              Ej. Bulto × 50 kg, Caja × 12 o Rollo × 100 m. Luego podrás sumar
              otras presentaciones.
            </HelpNotePopover>
          </div>

          <FieldGroup>
            <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-3">
              <Field
                className="sm:col-span-2"
                data-invalid={Boolean(errors.presName) || undefined}
              >
                <FieldLabel htmlFor="create-pres-name">
                  Nombre de presentación
                </FieldLabel>
                <Input
                  id="create-pres-name"
                  value={presName}
                  onChange={(e) => setPresName(e.target.value)}
                  aria-invalid={Boolean(errors.presName)}
                  placeholder="Ej. Unidad, Caja × 12, Bolsa 1 kg"
                  autoComplete="off"
                />
                {errors.presName && <FieldError>{errors.presName}</FieldError>}
              </Field>

              <Field data-invalid={Boolean(errors.factor) || undefined}>
                <FieldLabel htmlFor="create-pres-factor">
                  <span>Factor ({getBaseUnitShortLabel(baseUnit)})</span>
                  <HelpNotePopover title="¿Cuántas trae?">
                    Si vendes una caja de 12, escribe 12. Si es una sola unidad,
                    deja 1.
                  </HelpNotePopover>
                </FieldLabel>
                <Input
                  id="create-pres-factor"
                  type="text"
                  inputMode="decimal"
                  value={factor}
                  onChange={(e) => setFactor(e.target.value)}
                  aria-invalid={Boolean(errors.factor)}
                  className="tabular-nums"
                />
                {errors.factor && <FieldError>{errors.factor}</FieldError>}
              </Field>
            </div>

            <Field>
              <FieldLabel htmlFor="create-pres-barcode">
                <span>Código de barras (opcional)</span>
                <HelpNotePopover title="¿Tienes lector USB?">
                  Haz clic aquí y escanea el producto. El cursor pasará solo al
                  precio.
                </HelpNotePopover>
              </FieldLabel>
              <div className="relative flex items-center">
                <BarcodeIcon
                  aria-hidden="true"
                  className="pointer-events-none absolute left-3 size-4 text-muted-foreground"
                />
                <Input
                  id="create-pres-barcode"
                  value={barcode}
                  onChange={(e) => {
                    setBarcode(e.target.value)
                    if (barcodeConflict) setBarcodeConflict(null)
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                      e.preventDefault()
                      priceRef.current?.focus()
                      priceRef.current?.select()
                    }
                  }}
                  placeholder="Escanea o escribe el código"
                  autoComplete="off"
                  autoCorrect="off"
                  spellCheck={false}
                  className="pl-9 font-mono text-sm"
                />
              </div>
            </Field>

            {barcodeConflict && (
              <DuplicateBarcodeAlert
                conflict={barcodeConflict}
                onNavigate={onOpenProduct}
              />
            )}

            <Field data-invalid={Boolean(errors.price) || undefined}>
              <FieldLabel htmlFor="create-pres-price">
                Precio de venta (COP)
              </FieldLabel>
              <div className="relative flex items-center">
                <span
                  aria-hidden="true"
                  className="pointer-events-none absolute left-3.5 text-xl font-bold text-muted-foreground"
                >
                  $
                </span>
                <Input
                  ref={priceRef}
                  id="create-pres-price"
                  type="text"
                  inputMode="numeric"
                  autoComplete="off"
                  value={priceInput}
                  onChange={(e) => {
                    setPriceInput(e.target.value)
                    if (errors.price) setErrors((prev) => ({ ...prev, price: '' }))
                  }}
                  onKeyDown={(e) => {
                    const now = performance.now()
                    if (e.key.length === 1 && /\d/.test(e.key)) {
                      if (now - lastPriceKeyRef.current < 65) {
                        rapidPriceDigitsRef.current += 1
                      } else {
                        rapidPriceDigitsRef.current = 1
                      }
                      lastPriceKeyRef.current = now
                    } else if (e.key === 'Enter' && rapidPriceDigitsRef.current >= 8) {
                      e.preventDefault()
                      rapidPriceDigitsRef.current = 0
                      setErrors((prev) => ({
                        ...prev,
                        price: 'Parece un código de barras, no un precio.',
                      }))
                    }
                  }}
                  aria-invalid={Boolean(errors.price)}
                  placeholder="0"
                  className="h-12 pl-9 text-right text-2xl font-extrabold tabular-nums"
                />
              </div>
              {errors.price && <FieldError>{errors.price}</FieldError>}
            </Field>

            <div
              className={
                taxType === 'inc'
                  ? 'grid grid-cols-1 items-end gap-4 sm:grid-cols-[1fr_132px]'
                  : 'grid grid-cols-1 gap-4'
              }
            >
              <Field>
                <FieldLabel htmlFor="create-pres-tax">
                  <span>Impuesto DIAN</span>
                  <HelpNotePopover title="¿Qué impuesto lleva?">
                    Elige si cobra IVA (5% o 19%), Impoconsumo o está excluido o
                    exento.
                  </HelpNotePopover>
                </FieldLabel>
                <Select
                  items={TAX_TYPE_OPTIONS}
                  value={taxType}
                  onValueChange={(val) => {
                    if (val) handleTaxTypeChange(val)
                  }}
                >
                  <SelectTrigger id="create-pres-tax" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {TAX_TYPE_OPTIONS.map((opt) => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {opt.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </Field>

              {taxType === 'inc' && (
                <Field data-invalid={Boolean(errors.taxRate) || undefined}>
                  <FieldLabel htmlFor="create-pres-tax-rate">
                    Tarifa INC (%)
                  </FieldLabel>
                  <Input
                    id="create-pres-tax-rate"
                    type="text"
                    inputMode="decimal"
                    value={taxRate}
                    onChange={(e) => setTaxRate(e.target.value)}
                    aria-invalid={Boolean(errors.taxRate)}
                    placeholder="8.00"
                    className="tabular-nums"
                  />
                  {errors.taxRate && <FieldError>{errors.taxRate}</FieldError>}
                </Field>
              )}
            </div>

            {taxTypeAllowsIncludesTax(taxType) && (
              <Field orientation="horizontal">
                <Switch
                  id="create-price-includes-tax"
                  checked={priceIncludesTax}
                  onCheckedChange={setPriceIncludesTax}
                />
                <FieldLabel
                  htmlFor="create-price-includes-tax"
                  className="cursor-pointer font-normal"
                >
                  El precio ya incluye impuesto
                </FieldLabel>
              </Field>
            )}

            <TaxBreakdownCard
              priceInput={priceInput}
              taxType={taxType}
              taxRate={taxRate}
              priceIncludesTax={
                taxTypeAllowsIncludesTax(taxType) ? priceIncludesTax : true
              }
            />
          </FieldGroup>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-card px-5 py-3.5">
        <Button
          type="button"
          variant="outline"
          disabled={isBusy}
          onClick={() => {
            void validateAndSubmit(true)
          }}
        >
          Guardar y crear otro
        </Button>
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="ghost"
            onClick={onClose}
            disabled={isBusy}
          >
            Cancelar
          </Button>
          <Button type="submit" disabled={isBusy}>
            {isBusy && <Spinner data-icon="inline-start" />}
            Guardar producto
          </Button>
        </div>
      </div>
    </form>
  )
}

/* ==========================================================================
   2. Edit Product View (with static Quipu PresentationCord & comparator)
   ========================================================================== */
function EditProductView({
  product,
  isLoading,
  isError,
  onRetry,
  canEdit,
  canViewKardex,
  onClose,
  categoryItems,
  onEditPresentation,
  onSaved,
  onDeleted,
  onOpenLots,
}: {
  product: ProductDetail | undefined
  isLoading: boolean
  isError: boolean
  onRetry: () => void
  canEdit: boolean
  canViewKardex: boolean
  onClose: () => void
  categoryItems: Array<{ value: string | null; label: string }>
  onEditPresentation: (presentation: Presentation | null) => void
  onSaved: () => Promise<void>
  onDeleted: () => Promise<void>
  onOpenLots: () => void
}) {
  const { mutateAsync: updateProduct, mutation: updateMutation } =
    useUpdate<ProductDetail>()
  const { mutateAsync: deleteProduct, mutation: deleteMutation } = useDelete()
  const { showSuccess, showError } = useKipuToast()

  const [name, setName] = useState(product?.name ?? '')
  const [categoryId, setCategoryId] = useState<string | null>(
    product?.category_id ?? null,
  )
  const [baseUnit, setBaseUnit] = useState<BaseUnit>(
    product?.base_unit ?? 'unit',
  )
  const [isActive, setIsActive] = useState(product?.is_active ?? true)
  const [minStock, setMinStock] = useState(
    product ? formatDecimalInput(product.min_stock) : '0',
  )
  const [negStock, setNegStock] = useState<NegativeStockOption>(
    boolToNegStock(product?.allow_negative_stock),
  )
  const [moreOpen, setMoreOpen] = useState(false)
  const [adjustOpen, setAdjustOpen] = useState(false)
  const [confirmLeave, setConfirmLeave] = useState(false)
  const { data: user } = useGetIdentity<Principal>()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleteBlockedHint, setDeleteBlockedHint] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const savingRef = useRef(false)
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  if (isError) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
        <SheetHeader className="p-0 text-center">
          <SheetTitle className="text-base font-bold text-destructive">
            No pudimos cargar el producto
          </SheetTitle>
          <SheetDescription className="text-xs">
            Revisa tu conexión o verifica si el producto fue eliminado.
          </SheetDescription>
        </SheetHeader>
        <Button type="button" variant="outline" size="sm" onClick={onRetry}>
          Reintentar
        </Button>
      </div>
    )
  }

  if (isLoading || !product) {
    return (
      <div className="flex flex-col gap-4 p-5">
        <SheetHeader className="sr-only">
          <SheetTitle>Cargando producto</SheetTitle>
          <SheetDescription>Cargando detalle del producto</SheetDescription>
        </SheetHeader>
        <Skeleton className="h-6 w-48" />
        <Skeleton className="h-10 w-full" />
        <Skeleton className="h-10 w-full" />
        <Skeleton className="h-32 w-full" />
      </div>
    )
  }

  const baseUnitLocked = product.presentations.length > 0
  const minMilli = normalizeDecimalString(minStock || '0')
  // Lot tracking is saved apart and reloads the form, which would drop these.
  const dirty =
    canEdit &&
    (name !== product.name ||
      categoryId !== product.category_id ||
      baseUnit !== product.base_unit ||
      isActive !== product.is_active ||
      negStockToBool(negStock) !== product.allow_negative_stock ||
      minMilli === null ||
      parseDecimalToMilli(minMilli) !== parseDecimalToMilli(product.min_stock))
  // The warehouse cannot turn lots on, and the cashier cannot read them.
  const showLots = product.requires_lot
    ? canViewKardex
    : canEdit && hasLotsModule(user)
  const openLots = () => (dirty ? setConfirmLeave(true) : onOpenLots())
  const sortedPresentations = [...product.presentations].sort((a, b) => {
    const am = parseDecimalToMilli(a.conversion_factor) ?? 0n
    const bm = parseDecimalToMilli(b.conversion_factor) ?? 0n
    return bm > am ? 1 : bm < am ? -1 : 0
  })

  const handleSave = async (event: FormEvent) => {
    event.preventDefault()
    if (!canEdit || savingRef.current) return
    const trimmed = name.trim()
    if (!trimmed) {
      setError('El nombre del producto es obligatorio.')
      return
    }
    const normalizedMin = normalizeDecimalString(minStock || '0')
    if (normalizedMin === null) {
      setError(
        'Stock mínimo inválido (sin puntos de miles; usa coma para decimales).',
      )
      return
    }

    setError(null)
    savingRef.current = true
    setSaving(true)
    try {
      await updateProduct({
        resource: 'products',
        id: product.id,
        values: {
          name: trimmed,
          category_id: categoryId,
          base_unit: baseUnit,
          min_stock: normalizedMin,
          allow_negative_stock: negStockToBool(negStock),
          is_active: isActive,
        },
      })
      await onSaved()
      showSuccess('Cambios guardados')
    } catch (err) {
      const msg = mapCatalogErrorMessage(
        err,
        'No pudimos guardar los cambios del producto.',
      )
      if (!mountedRef.current) {
        showError(msg)
        return
      }
      setError(msg)
    } finally {
      savingRef.current = false
      if (mountedRef.current) setSaving(false)
    }
  }

  const handleDelete = async () => {
    if (savingRef.current) return
    savingRef.current = true
    try {
      await deleteProduct({ resource: 'products', id: product.id })
      showSuccess(`Producto "${product.name}" eliminado`)
      if (mountedRef.current) {
        await onDeleted()
      }
    } catch (err) {
      const msg = mapCatalogErrorMessage(err, 'No pudimos eliminar el producto.')
      if (!mountedRef.current) {
        showError(msg)
        return
      }
      if (isConflictError(err)) {
        setDeleteBlockedHint(true)
        setConfirmDelete(false)
        return
      }
      showError(msg)
    } finally {
      savingRef.current = false
    }
  }

  const handleDeactivateInstead = async () => {
    try {
      await updateProduct({
        resource: 'products',
        id: product.id,
        values: {
          name: product.name,
          category_id: product.category_id,
          base_unit: product.base_unit,
          min_stock: product.min_stock,
          allow_negative_stock: product.allow_negative_stock,
          is_active: false,
        },
      })
      setDeleteBlockedHint(false)
      await onSaved()
      showSuccess(`Producto "${product.name}" desactivado`)
    } catch {
      showError('No pudimos desactivar el producto.')
    }
  }

  return (
    <div className="flex h-full flex-col">
      <SheetHeader className="border-b border-border bg-card px-5 py-4 pr-12">
        <div className="flex items-center gap-2">
          <SheetTitle className="truncate text-lg font-bold">
            {product.name}
          </SheetTitle>
          {!product.is_active && (
            <Badge variant="secondary">Inactivo</Badge>
          )}
          {!canEdit && <Badge variant="outline">Solo lectura</Badge>}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SheetDescription>
            {product.presentations.length === 1
              ? '1 presentación configurada'
              : `${product.presentations.length} presentaciones configuradas`}
          </SheetDescription>
          {canViewKardex && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="ml-auto h-10 shrink-0 px-2 text-xs font-semibold text-monte hover:bg-monte-tint hover:text-monte"
              onClick={() => setAdjustOpen(true)}
            >
              Ajustar stock
            </Button>
          )}
          {canViewKardex && (
            <Button
              variant="ghost"
              size="sm"
              nativeButton={false}
              className="h-7 shrink-0 px-2 text-xs font-semibold text-monte hover:bg-monte-tint hover:text-monte"
              onClick={onClose}
              render={<Link to={`/catalogo/productos/${product.id}/kardex`} />}
            >
              <HistoryIcon data-icon="inline-start" />
              Ver kárdex
            </Button>
          )}
        </div>
      </SheetHeader>

      {canViewKardex && (
        <AdjustStockDialog
          open={adjustOpen}
          onOpenChange={setAdjustOpen}
          productId={product.id}
        />
      )}

      <div className="flex flex-1 flex-col gap-5 overflow-y-auto px-5 py-5">
        <form id="edit-product-form" onSubmit={handleSave}>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="edit-product-name">Nombre</FieldLabel>
              <Input
                id="edit-product-name"
                value={name}
                disabled={!canEdit}
                onChange={(e) => setName(e.target.value)}
                required
              />
            </Field>

            <div className="grid grid-cols-1 items-start gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="edit-product-category">
                  Categoría
                </FieldLabel>
                <Select
                  items={categoryItems}
                  value={categoryId}
                  disabled={!canEdit}
                  onValueChange={(val) => setCategoryId(val)}
                >
                  <SelectTrigger id="edit-product-category" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {categoryItems.map((item) => (
                        <SelectItem
                          key={item.value ?? '__none__'}
                          value={item.value}
                        >
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </Field>

              <Field data-disabled={baseUnitLocked || !canEdit || undefined}>
                <FieldLabel htmlFor="edit-product-unit">
                  <span>Unidad base</span>
                  {baseUnitLocked && (
                    <LockIcon
                      aria-label="Unidad bloqueada"
                      className="size-3.5 text-muted-foreground"
                    />
                  )}
                </FieldLabel>
                <Select
                  items={BASE_UNIT_OPTIONS}
                  value={baseUnit}
                  disabled={baseUnitLocked || !canEdit}
                  onValueChange={(val) => {
                    if (val) setBaseUnit(val)
                  }}
                >
                  <SelectTrigger id="edit-product-unit" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {BASE_UNIT_OPTIONS.map((opt) => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {opt.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                {baseUnitLocked && (
                  <FieldDescription className="text-xs">
                    Fija porque ya tiene presentaciones.
                  </FieldDescription>
                )}
              </Field>
            </div>

            {canEdit && (
              <Field orientation="horizontal">
                <Switch
                  id="edit-product-active"
                  checked={isActive}
                  onCheckedChange={setIsActive}
                />
                <FieldLabel
                  htmlFor="edit-product-active"
                  className="cursor-pointer font-normal"
                >
                  Producto activo para la venta
                </FieldLabel>
              </Field>
            )}

            <Collapsible open={moreOpen} onOpenChange={setMoreOpen}>
              <CollapsibleTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="-ml-2 text-xs text-muted-foreground"
                  />
                }
              >
                <ChevronDownIcon
                  data-icon="inline-start"
                  className={moreOpen ? 'rotate-180 transition-transform' : 'transition-transform'}
                />
                Más opciones
              </CollapsibleTrigger>
              <CollapsibleContent className="mt-3 rounded-lg border border-border bg-background/60 p-3.5">
                <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="edit-min-stock">
                      <span>
                        Stock mínimo ({getBaseUnitShortLabel(baseUnit)})
                      </span>
                      <HelpNotePopover title="¿Cuándo te avisamos?">
                        Te avisamos cuando queden estas unidades o menos. En 0 no
                        genera alerta.
                      </HelpNotePopover>
                    </FieldLabel>
                    <Input
                      id="edit-min-stock"
                      type="text"
                      inputMode="decimal"
                      disabled={!canEdit}
                      value={minStock}
                      onChange={(e) => setMinStock(e.target.value)}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-neg-stock">
                      <span>Venta sin stock</span>
                      <HelpNotePopover title="¿Vender si llega a 0?">
                        Define si caja puede seguir vendiendo este producto
                        aunque el inventario marque cero.
                      </HelpNotePopover>
                    </FieldLabel>
                    <Select
                      items={NEGATIVE_STOCK_ITEMS}
                      value={negStock}
                      disabled={!canEdit}
                      onValueChange={(val) => {
                        if (val) setNegStock(val)
                      }}
                    >
                      <SelectTrigger id="edit-neg-stock" className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent alignItemWithTrigger={false}>
                        <SelectGroup>
                          {NEGATIVE_STOCK_ITEMS.map((opt) => (
                            <SelectItem key={opt.value} value={opt.value}>
                              {opt.label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </Field>
                </div>
              </CollapsibleContent>
            </Collapsible>

            {error && <FieldError>{error}</FieldError>}
          </FieldGroup>
        </form>

        <Separator />

        {showLots && (
          <>
            <LotsRow product={product} onOpen={openLots} />
            <Separator />
          </>
        )}

        <AlertDialog open={confirmLeave} onOpenChange={setConfirmLeave}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Tienes cambios sin guardar</AlertDialogTitle>
              <AlertDialogDescription>
                Si sales ahora, lo que cambiaste en este producto se pierde.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Seguir editando</AlertDialogCancel>
              <AlertDialogAction variant="destructive" onClick={onOpenLots}>
                Salir sin guardar
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>

        {/* Presentations list + Static Quipu Cord */}
        <section aria-labelledby="presentations-heading" className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2">
                <h2
                  id="presentations-heading"
                  className="text-sm font-bold text-foreground"
                >
                  Presentaciones y precios
                </h2>
                <HelpNotePopover title="¿Cómo funcionan?" size="tall">
                  Un mismo producto puede venderse entero o por partes (ej. Paca
                  × 12 y Unidad). La cuerda muestra cuántas unidades trae cada
                  empaque y al vender en caja Kipu descuenta todo del mismo
                  inventario.
                </HelpNotePopover>
              </div>
              <p className="text-xs text-muted-foreground">
                Del todo se suelta una parte · ordenadas de mayor a menor.
              </p>
            </div>
            {canEdit && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onEditPresentation(null)}
              >
                <PlusIcon data-icon="inline-start" />
                Agregar
              </Button>
            )}
          </div>

          {sortedPresentations.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border-strong/60 bg-paper-note/60 p-4 text-center text-xs text-muted-foreground">
              Este producto aún no tiene presentaciones ni precio de venta.
            </div>
          ) : (
            <div className="flex items-start gap-2.5">
              <PresentationCord
                conversionFactors={sortedPresentations.map(
                  (p) => p.conversion_factor,
                )}
              />
              <div className="flex min-w-0 flex-1 flex-col gap-2.5">
                {sortedPresentations.map((pres) => {
                  const unitCents = computeUnitPriceCents(
                    pres.sale_price_cents,
                    pres.conversion_factor,
                  )
                  const unitLabel = getBaseUnitShortLabel(product.base_unit)
                  const taxMeta = getTaxTypeMeta(pres.tax_type)
                  return (
                    <button
                      key={pres.id}
                      type="button"
                      onClick={() => onEditPresentation(pres)}
                      className="group flex min-h-[65px] w-full cursor-pointer items-center justify-between gap-3 rounded-lg border border-border bg-card px-3.5 py-2.5 text-left transition-colors hover:border-monte hover:bg-monte-tint/30 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="truncate text-sm font-semibold text-foreground group-hover:text-monte">
                            {pres.name}
                          </span>
                          {!pres.is_active && (
                            <Badge variant="secondary" className="text-[10px]">
                              Inactiva
                            </Badge>
                          )}
                        </div>
                        <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
                          <span className="tabular-nums">
                            × {formatFactor(pres.conversion_factor)} {unitLabel}
                          </span>
                          <span>·</span>
                          <span>{taxMeta.shortLabel}</span>
                          {pres.barcode && (
                            <>
                              <span>·</span>
                              <span className="font-mono text-[11px]">
                                {pres.barcode}
                              </span>
                            </>
                          )}
                        </div>
                      </div>
                      <div className="shrink-0 text-right">
                        <div className="text-sm font-extrabold tabular-nums text-foreground">
                          {formatCop(pres.sale_price_cents)}
                        </div>
                        {unitCents !== null &&
                          pres.conversion_factor !== '1.000' &&
                          pres.conversion_factor !== '1' && (
                            <div className="text-[11px] tabular-nums text-muted-foreground">
                              {formatCop(unitCents)} / {unitLabel}
                            </div>
                          )}
                      </div>
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </section>

        {deleteBlockedHint && (
          <div
            role="alert"
            className="flex flex-col gap-2 rounded-lg border border-border bg-paper-note p-3 text-xs"
          >
            <p className="font-semibold text-foreground">
              Este producto ya tiene historial de ventas o inventario.
            </p>
            <p className="text-muted-foreground">
              No se puede eliminar definitivamente, pero puedes desactivarlo para
              ocultarlo en caja.
            </p>
            <div className="flex justify-end">
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={handleDeactivateInstead}
              >
                Desactivar producto
              </Button>
            </div>
          </div>
        )}
      </div>

      {canEdit && (
        <div className="flex items-center justify-between gap-2 border-t border-border bg-card px-5 py-3.5">
          {confirmDelete ? (
            <div className="flex items-center gap-2">
              <span className="text-xs font-medium text-destructive">
                ¿Eliminar definitivamente?
              </span>
              <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={handleDelete}
              >
                {deleteMutation.isPending && <Spinner data-icon="inline-start" />}
                Sí, eliminar
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setConfirmDelete(false)}
              >
                No
              </Button>
            </div>
          ) : (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-destructive hover:bg-destructive-tint hover:text-destructive"
              onClick={() => setConfirmDelete(true)}
            >
              <Trash2Icon data-icon="inline-start" />
              Eliminar
            </Button>
          )}

          <Button
            type="submit"
            form="edit-product-form"
            disabled={saving || updateMutation.isPending}
          >
            {(saving || updateMutation.isPending) && (
              <Spinner data-icon="inline-start" />
            )}
            Guardar cambios
          </Button>
        </div>
      )}
    </div>
  )
}

/** Where a product stands on lots, and the way to them. */
function LotsRow({
  product,
  onOpen,
}: {
  product: ProductDetail
  onOpen: () => void
}) {
  const { data } = useQuery({
    queryKey: ['product-batches', product.id],
    queryFn: () => getProductBatches(product.id),
    enabled: product.requires_lot,
    retry: false,
  })
  const lots = data ? splitLots(data.batches).lotCount : null
  const expired = data ? parseQtyToMilli(data.expired) : 0n

  return (
    <div className="flex items-center justify-between gap-3">
      <p className="min-w-0 text-sm">
        <span className="font-bold">Lotes y vencimiento</span>
        <span className="text-muted-foreground">
          {!product.requires_lot
            ? ' · Sin control'
            : lots !== null &&
              ` · ${lots === 1 ? '1 lote' : `${lots} lotes`}`}
        </span>
        {expired > 0n && (
          <span className="font-semibold text-destructive">
            {' · '}
            {formatMilli(expired)} {getBaseUnitShortLabel(product.base_unit)}{' '}
            vencidas
          </span>
        )}
      </p>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="h-9 shrink-0"
        onClick={onOpen}
      >
        {product.requires_lot ? 'Ver lotes' : 'Activar'}
      </Button>
    </div>
  )
}

/* ==========================================================================
   3. Edit / Add Presentation View (48px COP price + DIAN + 409 barcode recovery)
   ========================================================================== */
function PresentationFormView({
  product,
  presentation,
  canEdit,
  onBack,
  onOpenProduct,
  onSaved,
}: {
  product: ProductDetail | undefined
  presentation: Presentation | null
  canEdit: boolean
  onBack: () => void
  onOpenProduct: (productId: string) => void
  onSaved: () => Promise<void>
}) {
  const isEditing = Boolean(presentation)
  const { showSuccess, showError } = useKipuToast()
  const { mutate: checkError } = useOnError()
  const invalidate = useInvalidate()

  const [name, setName] = useState(presentation?.name ?? '')
  const [factor, setFactor] = useState(
    presentation ? formatDecimalInput(presentation.conversion_factor) : '1',
  )
  const [barcode, setBarcode] = useState(presentation?.barcode ?? '')
  const [priceInput, setPriceInput] = useState(
    presentation ? formatCopInput(presentation.sale_price_cents) : '',
  )
  const [taxType, setTaxType] = useState<TaxType>(
    presentation?.tax_type ?? 'excluido',
  )
  const [taxRate, setTaxRate] = useState(presentation?.tax_rate ?? '0.00')
  const [priceIncludesTax, setPriceIncludesTax] = useState(
    presentation?.price_includes_tax ?? true,
  )
  const [isActive, setIsActive] = useState(presentation?.is_active ?? true)

  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleteBlockedHint, setDeleteBlockedHint] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [barcodeConflict, setBarcodeConflict] = useState<LookupResult | null>(
    null,
  )

  const priceRef = useRef<HTMLInputElement>(null)
  const savingRef = useRef(false)
  const mountedRef = useRef(true)
  const lastPriceKeyRef = useRef(0)
  const rapidPriceDigitsRef = useRef(0)
  const unitLabel = product ? getBaseUnitShortLabel(product.base_unit) : 'und'

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const handleTaxTypeChange = (next: TaxType) => {
    setTaxType(next)
    setTaxRate(defaultTaxRateForType(next))
    if (!taxTypeAllowsIncludesTax(next)) {
      setPriceIncludesTax(true)
    }
  }

  const handleSubmit = async (event?: FormEvent) => {
    event?.preventDefault()
    if (!canEdit || !product || savingRef.current) return

    const nextErrors: Record<string, string> = {}
    const trimmedName = name.trim()
    if (!trimmedName) {
      nextErrors.name = 'Ingresa el nombre de la presentación.'
    }

    const normalizedFactor = normalizeDecimalString(factor)
    const factorMilli = normalizedFactor
      ? parseDecimalToMilli(normalizedFactor)
      : null
    if (!normalizedFactor || factorMilli === null || factorMilli <= 0n) {
      nextErrors.factor =
        'Número mayor a 0 (sin puntos de miles; coma para decimales).'
    }

    const priceCents = parseCopInputToCents(priceInput)
    if (priceCents === null || priceCents < 0) {
      nextErrors.price =
        'Ingresa un precio válido en COP (usa puntos solo para miles).'
    }

    let normalizedRate = defaultTaxRateForType(taxType)
    if (taxType === 'inc') {
      const rate = normalizeRateString(taxRate)
      if (!rate || rate === '0.00') {
        nextErrors.taxRate = 'Ingresa una tarifa INC mayor a 0%.'
      } else {
        normalizedRate = rate
      }
    }

    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors)
      return
    }

    setErrors({})
    setBarcodeConflict(null)
    savingRef.current = true
    setSaving(true)

    const trimmedBarcode = barcode.trim()
    const effectiveIncludesTax = taxTypeAllowsIncludesTax(taxType)
      ? priceIncludesTax
      : true

    try {
      if (isEditing && presentation) {
        await updatePresentation(presentation.id, {
          name: trimmedName,
          conversion_factor: normalizedFactor!,
          barcode: trimmedBarcode || null,
          sale_price_cents: priceCents!,
          price_includes_tax: effectiveIncludesTax,
          tax_type: taxType,
          tax_rate: normalizedRate,
          is_active: isActive,
        })
        showSuccess(`Presentación "${trimmedName}" actualizada`)
      } else {
        await createPresentation(product.id, {
          name: trimmedName,
          conversion_factor: normalizedFactor!,
          ...(trimmedBarcode ? { barcode: trimmedBarcode } : {}),
          sale_price_cents: priceCents!,
          price_includes_tax: effectiveIncludesTax,
          tax_type: taxType,
          tax_rate: normalizedRate,
        })
        showSuccess(`Presentación "${trimmedName}" agregada`)
      }
      await invalidate({
        resource: 'products',
        id: product.id,
        invalidates: ['detail', 'list'],
      })
      if (mountedRef.current) {
        await onSaved()
      }
    } catch (err) {
      checkError(err)
      const msg = mapCatalogErrorMessage(
        err,
        'No pudimos guardar la presentación.',
      )
      if (!mountedRef.current) {
        showError(msg)
        return
      }
      if (isConflictError(err)) {
        if (trimmedBarcode) {
          const existing = await lookupBarcode(trimmedBarcode).catch(() => null)
          if (
            mountedRef.current &&
            existing &&
            existing.presentation_id !== presentation?.id
          ) {
            setBarcodeConflict(existing)
            return
          }
        }
        setErrors((prev) => ({
          ...prev,
          name: 'Ya existe otra presentación con ese nombre en este producto.',
        }))
        return
      }
      showError(msg)
    } finally {
      savingRef.current = false
      if (mountedRef.current) setSaving(false)
    }
  }

  const handleDelete = async () => {
    if (!presentation || !product || savingRef.current) return
    savingRef.current = true
    setDeleting(true)
    try {
      await deletePresentation(presentation.id)
      showSuccess(`Presentación "${presentation.name}" eliminada`)
      await invalidate({
        resource: 'products',
        id: product.id,
        invalidates: ['detail', 'list'],
      })
      if (mountedRef.current) {
        await onSaved()
      }
    } catch (err) {
      checkError(err)
      if (!mountedRef.current) return
      if (isConflictError(err)) {
        setDeleteBlockedHint(true)
        setConfirmDelete(false)
        return
      }
      showError(
        mapCatalogErrorMessage(err, 'No pudimos eliminar la presentación.'),
      )
    } finally {
      savingRef.current = false
      if (mountedRef.current) setDeleting(false)
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      onKeyDown={(e) => {
        if (
          (e.ctrlKey || e.metaKey) &&
          e.key === 'Enter' &&
          !e.repeat &&
          canEdit
        ) {
          e.preventDefault()
          void handleSubmit()
        }
      }}
      className="flex h-full flex-col"
    >
      <SheetHeader className="border-b border-border bg-card px-5 py-4 pr-12">
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            onClick={onBack}
            aria-label="Volver al producto"
            className="-ml-1.5"
          >
            <ArrowLeftIcon />
          </Button>
          <div className="min-w-0">
            <SheetTitle className="truncate text-base font-bold">
              {isEditing ? 'Editar presentación' : 'Nueva presentación'}
            </SheetTitle>
            {product && (
              <SheetDescription className="truncate text-xs">
                {product.name}
              </SheetDescription>
            )}
          </div>
        </div>
      </SheetHeader>

      <div className="flex flex-1 flex-col gap-5 overflow-y-auto px-5 py-5">
        <FieldGroup>
          {/* 48px focal COP price input */}
          <Field data-invalid={Boolean(errors.price) || undefined}>
            <FieldLabel htmlFor="pres-price">Precio de venta (COP)</FieldLabel>
            <div className="relative flex items-center">
              <span
                aria-hidden="true"
                className="pointer-events-none absolute left-3.5 text-xl font-bold text-muted-foreground"
              >
                $
              </span>
              <Input
                ref={priceRef}
                id="pres-price"
                type="text"
                inputMode="numeric"
                autoComplete="off"
                disabled={!canEdit}
                value={priceInput}
                onChange={(e) => {
                  setPriceInput(e.target.value)
                  if (errors.price) setErrors((prev) => ({ ...prev, price: '' }))
                }}
                onKeyDown={(e) => {
                  const now = performance.now()
                  if (e.key.length === 1 && /\d/.test(e.key)) {
                    if (now - lastPriceKeyRef.current < 65) {
                      rapidPriceDigitsRef.current += 1
                    } else {
                      rapidPriceDigitsRef.current = 1
                    }
                    lastPriceKeyRef.current = now
                  } else if (e.key === 'Enter' && rapidPriceDigitsRef.current >= 8) {
                    e.preventDefault()
                    rapidPriceDigitsRef.current = 0
                    setErrors((prev) => ({
                      ...prev,
                      price: 'Parece un código de barras, no un precio.',
                    }))
                  }
                }}
                aria-invalid={Boolean(errors.price)}
                placeholder="0"
                className="h-12 pl-9 text-right text-2xl font-extrabold tabular-nums"
              />
            </div>
            {errors.price && <FieldError>{errors.price}</FieldError>}
          </Field>

          <TaxBreakdownCard
            priceInput={priceInput}
            taxType={taxType}
            taxRate={taxRate}
            priceIncludesTax={
              taxTypeAllowsIncludesTax(taxType) ? priceIncludesTax : true
            }
          />

          <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-3">
            <Field
              className="sm:col-span-2"
              data-invalid={Boolean(errors.name) || undefined}
            >
              <FieldLabel htmlFor="pres-name">Nombre</FieldLabel>
              <Input
                id="pres-name"
                disabled={!canEdit}
                value={name}
                onChange={(e) => setName(e.target.value)}
                aria-invalid={Boolean(errors.name)}
                placeholder="Ej. Caja × 12, Blíster × 10, Unidad"
                autoComplete="off"
              />
              {errors.name && <FieldError>{errors.name}</FieldError>}
            </Field>

            <Field data-invalid={Boolean(errors.factor) || undefined}>
              <FieldLabel htmlFor="pres-factor">
                <span>Factor ({unitLabel})</span>
                <HelpNotePopover title="¿Cuántas trae?">
                  Si vendes una caja de 12, escribe 12. Si es una sola unidad,
                  deja 1.
                </HelpNotePopover>
              </FieldLabel>
              <Input
                id="pres-factor"
                type="text"
                inputMode="decimal"
                disabled={!canEdit}
                value={factor}
                onChange={(e) => setFactor(e.target.value)}
                aria-invalid={Boolean(errors.factor)}
                className="tabular-nums"
              />
              {errors.factor && <FieldError>{errors.factor}</FieldError>}
            </Field>
          </div>

          <Field>
            <FieldLabel htmlFor="pres-barcode">
              <span>Código de barras (opcional)</span>
              <HelpNotePopover title="¿Tienes lector USB?">
                Haz clic aquí y escanea el producto. El cursor pasará solo al
                precio.
              </HelpNotePopover>
            </FieldLabel>
            <div className="relative flex items-center">
              <BarcodeIcon
                aria-hidden="true"
                className="pointer-events-none absolute left-3 size-4 text-muted-foreground"
              />
              <Input
                id="pres-barcode"
                disabled={!canEdit}
                value={barcode}
                onChange={(e) => {
                  setBarcode(e.target.value)
                  if (barcodeConflict) setBarcodeConflict(null)
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    priceRef.current?.focus()
                    priceRef.current?.select()
                  }
                }}
                placeholder="Escanea o escribe el código"
                autoComplete="off"
                autoCorrect="off"
                spellCheck={false}
                className="pl-9 font-mono text-sm"
              />
            </div>
          </Field>

          {barcodeConflict && (
            <DuplicateBarcodeAlert
              conflict={barcodeConflict}
              onNavigate={onOpenProduct}
            />
          )}

          <div
            className={
              taxType === 'inc'
                ? 'grid grid-cols-1 items-end gap-4 sm:grid-cols-[1fr_132px]'
                : 'grid grid-cols-1 gap-4'
            }
          >
            <Field>
              <FieldLabel htmlFor="pres-tax-type">
                <span>Impuesto DIAN</span>
                <HelpNotePopover title="¿Qué impuesto lleva?">
                  Elige si cobra IVA (5% o 19%), Impoconsumo o está excluido o
                  exento.
                </HelpNotePopover>
              </FieldLabel>
              <Select
                items={TAX_TYPE_OPTIONS}
                value={taxType}
                disabled={!canEdit}
                onValueChange={(val) => {
                  if (val) handleTaxTypeChange(val)
                }}
              >
                <SelectTrigger id="pres-tax-type" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  <SelectGroup>
                    {TAX_TYPE_OPTIONS.map((opt) => (
                      <SelectItem key={opt.value} value={opt.value}>
                        {opt.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </Field>

            {taxType === 'inc' && (
              <Field data-invalid={Boolean(errors.taxRate) || undefined}>
                <FieldLabel htmlFor="pres-tax-rate">Tarifa INC (%)</FieldLabel>
                <Input
                  id="pres-tax-rate"
                  type="text"
                  inputMode="decimal"
                  disabled={!canEdit}
                  value={taxRate}
                  onChange={(e) => setTaxRate(e.target.value)}
                  aria-invalid={Boolean(errors.taxRate)}
                  className="tabular-nums"
                />
                {errors.taxRate && <FieldError>{errors.taxRate}</FieldError>}
              </Field>
            )}
          </div>

          {taxTypeAllowsIncludesTax(taxType) && (
            <Field orientation="horizontal">
              <Switch
                id="pres-includes-tax"
                disabled={!canEdit}
                checked={priceIncludesTax}
                onCheckedChange={setPriceIncludesTax}
              />
              <FieldLabel
                htmlFor="pres-includes-tax"
                className="cursor-pointer font-normal"
              >
                El precio ya incluye impuesto
              </FieldLabel>
            </Field>
          )}

          {isEditing && canEdit && (
            <Field orientation="horizontal">
              <Switch
                id="pres-active"
                checked={isActive}
                onCheckedChange={setIsActive}
              />
              <FieldLabel
                htmlFor="pres-active"
                className="cursor-pointer font-normal"
              >
                Presentación activa para la venta
              </FieldLabel>
            </Field>
          )}

          {deleteBlockedHint && (
            <div
              role="alert"
              className="rounded-lg border border-border bg-paper-note p-3 text-xs text-foreground"
            >
              Esta presentación ya aparece en ventas anteriores y no puede
              eliminarse. Desactívala con el interruptor de arriba.
            </div>
          )}
        </FieldGroup>
      </div>

      {canEdit && (
        <div className="flex items-center justify-between gap-2 border-t border-border bg-card px-5 py-3.5">
          {isEditing ? (
            confirmDelete ? (
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  variant="destructive"
                  size="sm"
                  disabled={deleting}
                  onClick={handleDelete}
                >
                  {deleting && <Spinner data-icon="inline-start" />}
                  Confirmar
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => setConfirmDelete(false)}
                >
                  Cancelar
                </Button>
              </div>
            ) : (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="text-destructive hover:bg-destructive-tint hover:text-destructive"
                onClick={() => setConfirmDelete(true)}
              >
                <Trash2Icon data-icon="inline-start" />
                Eliminar
              </Button>
            )
          ) : (
            <Button type="button" variant="ghost" size="sm" onClick={onBack}>
              Cancelar
            </Button>
          )}

          <Button type="submit" disabled={saving}>
            {saving && <Spinner data-icon="inline-start" />}
            {isEditing ? 'Guardar presentación' : 'Agregar presentación'}
          </Button>
        </div>
      )}
    </form>
  )
}
