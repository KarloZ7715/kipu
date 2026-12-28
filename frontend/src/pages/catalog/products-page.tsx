import { useGetIdentity, useList, useOnError } from '@refinedev/core'
import {
  ArrowUpDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  PlusIcon,
  SearchIcon,
  UploadIcon,
  XIcon,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import {
  EmptyCatalogIllustration,
  EmptySearchIllustration,
} from '@/components/brand/kipu-svgs'
import { RowRope } from '@/components/brand/row-rope'
import {
  ProductDrawer,
  type ProductDrawerState,
} from '@/components/catalog/product-drawer'
import { QuickPricePopover } from '@/components/catalog/quick-price-popover'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useBarcodeScanner } from '@/hooks/use-barcode-scanner'
import { useElementWidth } from '@/hooks/use-element-width'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { getBaseUnitShortLabel } from '@/lib/money'
import type { Principal } from '@/providers/auth-provider'
import {
  type Category,
  lookupBarcode,
  type Presentation,
  type ProductDetail,
  type ProductSort,
} from '@/providers/data-provider'

type StatusFilter = 'all' | 'active' | 'inactive'

const PAGE_SIZE = 25

const PRODUCT_SORT_OPTIONS: ReadonlyArray<{
  value: ProductSort
  label: string
  sorter: {
    field: 'name' | 'created_at' | 'updated_at'
    order: 'asc' | 'desc'
  }
}> = [
  {
    value: 'name_asc',
    label: 'Nombre (A–Z)',
    sorter: { field: 'name', order: 'asc' },
  },
  {
    value: 'name_desc',
    label: 'Nombre (Z–A)',
    sorter: { field: 'name', order: 'desc' },
  },
  {
    value: 'created_desc',
    label: 'Más recientes',
    sorter: { field: 'created_at', order: 'desc' },
  },
  {
    value: 'created_asc',
    label: 'Más antiguos',
    sorter: { field: 'created_at', order: 'asc' },
  },
  {
    value: 'updated_desc',
    label: 'Última actualización',
    sorter: { field: 'updated_at', order: 'desc' },
  },
]

function pickAnchorPresentation(product: ProductDetail): Presentation | null {
  const active = product.presentations.filter((p) => p.is_active)
  if (active.length === 0) return null
  return active.reduce((best, current) =>
    current.sale_price_cents < best.sale_price_cents ? current : best,
  )
}

function getVisiblePages(current: number, totalPages: number): Array<number | 'ellipsis'> {
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, i) => i + 1)
  }
  const pages: Array<number | 'ellipsis'> = [1]
  const start = Math.max(2, current - 1)
  const end = Math.min(totalPages - 1, current + 1)
  if (start > 2) pages.push('ellipsis')
  for (let p = start; p <= end; p += 1) pages.push(p)
  if (end < totalPages - 1) pages.push('ellipsis')
  pages.push(totalPages)
  return pages
}

function PaginationBar({
  page,
  totalPages,
  total,
  isFetching,
  isLoading,
  onPageChange,
  position,
}: {
  page: number
  totalPages: number
  total: number
  isFetching: boolean
  isLoading: boolean
  onPageChange: (nextPage: number) => void
  position: 'top' | 'bottom'
}) {
  const [jumpValue, setJumpValue] = useState('')
  const visiblePages = getVisiblePages(page, totalPages)

  return (
    <div
      className={
        position === 'top'
          ? 'flex flex-wrap items-center justify-between gap-3 border-b border-border bg-background/40 px-4 py-2 text-xs text-muted-foreground'
          : 'flex flex-wrap items-center justify-between gap-3 border-t border-border bg-background/40 px-4 py-2.5 text-xs text-muted-foreground'
      }
    >
      <span className="tabular-nums">
        Mostrando {(page - 1) * PAGE_SIZE + 1}–
        {Math.min(page * PAGE_SIZE, total)} de {total}
        {isFetching && !isLoading ? ' · Actualizando...' : ''}
      </span>
      <nav aria-label="Paginación" className="flex flex-wrap items-center gap-1">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={page <= 1}
          onClick={() => onPageChange(Math.max(1, page - 1))}
        >
          <ChevronLeftIcon data-icon="inline-start" />
          Anterior
        </Button>

        <div className="flex items-center gap-1 px-1">
          {visiblePages.map((item, idx) =>
            item === 'ellipsis' ? (
              <span
                key={`e-${idx}`}
                aria-hidden="true"
                className="px-1.5 text-muted-foreground select-none"
              >
                …
              </span>
            ) : (
              <Button
                key={item}
                type="button"
                variant={item === page ? 'default' : 'ghost'}
                size="sm"
                aria-current={item === page ? 'page' : undefined}
                aria-label={`Página ${item}`}
                onClick={() => onPageChange(item)}
                className="min-w-7 px-2 tabular-nums"
              >
                {item}
              </Button>
            ),
          )}
        </div>

        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={page >= totalPages}
          onClick={() => onPageChange(Math.min(totalPages, page + 1))}
        >
          Siguiente
          <ChevronRightIcon data-icon="inline-end" />
        </Button>

        {totalPages > 5 && (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              const parsed = Number.parseInt(jumpValue, 10)
              if (Number.isInteger(parsed) && parsed >= 1 && parsed <= totalPages) {
                onPageChange(parsed)
                setJumpValue('')
              }
            }}
            className="ml-1 hidden items-center gap-1 sm:flex"
          >
            <Input
              type="text"
              inputMode="numeric"
              aria-label="Ir a página"
              placeholder="Ir a…"
              value={jumpValue}
              onChange={(e) => setJumpValue(e.target.value.replace(/\D/g, ''))}
              className="h-7 w-14 px-2 text-center text-xs tabular-nums focus:placeholder:text-transparent"
            />
          </form>
        )}
      </nav>
    </div>
  )
}

export function ProductsPage() {
  const { data: user } = useGetIdentity<Principal>()
  const canEdit = user?.role === 'owner' || user?.role === 'admin'
  const { showError } = useKipuToast()
  const { mutate: checkError } = useOnError()

  const [statusFilter, setStatusFilter] = useState<StatusFilter>('active')
  const [categoryFilter, setCategoryFilter] = useState<string | null>(null)
  const [sortOrder, setSortOrder] = useState<ProductSort>('name_asc')
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [scannedNotFoundCode, setScannedNotFoundCode] = useState<string | null>(
    null,
  )
  const [page, setPage] = useState(1)

  const [drawerState, setDrawerState] = useState<ProductDrawerState>({
    open: false,
  })
  const [quickPriceOpenId, setQuickPriceOpenId] = useState<string | null>(null)

  const searchInputRef = useRef<HTMLInputElement>(null)
  const scanSeqRef = useRef(0)
  const drawerOpenRef = useRef(false)
  const [tableRef, tableWidth] = useElementWidth<HTMLTableElement>()

  useEffect(() => {
    drawerOpenRef.current = drawerState.open
  }, [drawerState.open])

  useEffect(() => {
    document.title = 'Productos · Catálogo · Kipu'
  }, [])

  // Debounce search query smoothly
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedSearch(searchInput.trim())
      setPage(1)
    }, 200)
    return () => window.clearTimeout(timer)
  }, [searchInput])

  // Keyboard shortcuts: F2 -> focus search, Alt+N -> new product
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'F2') {
        event.preventDefault()
        searchInputRef.current?.focus()
        searchInputRef.current?.select()
      } else if (
        event.altKey &&
        !event.ctrlKey &&
        !event.metaKey &&
        !event.repeat &&
        event.key.toLowerCase() === 'n' &&
        canEdit &&
        !drawerState.open
      ) {
        event.preventDefault()
        setDrawerState({ open: true, mode: 'create' })
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [canEdit, drawerState.open])

  // Global USB HID barcode scanner listener
  useBarcodeScanner({
    enabled: !drawerState.open && !quickPriceOpenId,
    onScan: async (code) => {
      const seq = ++scanSeqRef.current
      try {
        const match = await lookupBarcode(code)
        if (seq !== scanSeqRef.current || drawerOpenRef.current) return
        if (match) {
          setScannedNotFoundCode(null)
          setDrawerState({
            open: true,
            mode: 'edit',
            productId: match.product_id,
          })
        } else {
          setScannedNotFoundCode(code)
          setSearchInput(code)
          setDebouncedSearch(code)
          setPage(1)
        }
      } catch (err) {
        if (seq !== scanSeqRef.current) return
        checkError(err)
        showError('No pudimos consultar el código escaneado.')
      }
    },
  })

  const { result: categoriesResult } = useList<Category>({
    resource: 'categories',
    pagination: { mode: 'off' },
  })
  const categories = useMemo(
    () => categoriesResult.data ?? [],
    [categoriesResult.data],
  )

  const categoryMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const cat of categories) map.set(cat.id, cat.name)
    return map
  }, [categories])

  const categoryFilterItems = useMemo(
    () => [
      { value: null as string | null, label: 'Todas las categorías' },
      ...categories.map((cat) => ({
        value: cat.id as string | null,
        label: cat.name,
      })),
    ],
    [categories],
  )

  const filters = useMemo(() => {
    const list: Array<{
      field: string
      operator: 'eq' | 'contains'
      value: string
    }> = []
    if (debouncedSearch) {
      list.push({ field: 'q', operator: 'contains', value: debouncedSearch })
    }
    if (categoryFilter) {
      list.push({
        field: 'category_id',
        operator: 'eq',
        value: categoryFilter,
      })
    }
    if (statusFilter === 'active') {
      list.push({ field: 'is_active', operator: 'eq', value: 'true' })
    } else if (statusFilter === 'inactive') {
      list.push({ field: 'is_active', operator: 'eq', value: 'false' })
    }
    return list
  }, [debouncedSearch, categoryFilter, statusFilter])

  const sorters = useMemo(() => {
    const match = PRODUCT_SORT_OPTIONS.find((opt) => opt.value === sortOrder)
    return match ? [match.sorter] : [PRODUCT_SORT_OPTIONS[0].sorter]
  }, [sortOrder])

  const {
    result: productsResult,
    query: { isLoading, isFetching, isError, refetch },
  } = useList<ProductDetail>({
    resource: 'products',
    pagination: {
      currentPage: page,
      pageSize: PAGE_SIZE,
    },
    filters,
    sorters,
  })

  const products = productsResult.data ?? []
  const total = productsResult.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const hasActiveFilters = Boolean(
    debouncedSearch || categoryFilter || statusFilter !== 'active',
  )

  const selectedProductId =
    drawerState.open && drawerState.mode !== 'create'
      ? drawerState.productId
      : quickPriceOpenId

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 px-5 py-6">
      {/* Page header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-extrabold tracking-tight text-foreground">
            Productos
          </h1>
          <p className="text-xs text-muted-foreground">
            {total === 1
              ? '1 producto en el catálogo'
              : `${total} productos en el catálogo`}
          </p>
        </div>

        {canEdit ? (
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="outline"
              nativeButton={false}
              render={<Link to="/catalogo/importar" />}
            >
              <UploadIcon data-icon="inline-start" />
              Importar
            </Button>
            <Button
              onClick={() => setDrawerState({ open: true, mode: 'create' })}
              className="active:scale-[0.96] transition-transform"
            >
              <PlusIcon data-icon="inline-start" />
              Nuevo producto
              <kbd className="ml-1.5 hidden rounded bg-primary-foreground/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold sm:inline-block">
                Alt+N
              </kbd>
            </Button>
          </div>
        ) : (
          <Badge variant="outline" className="text-xs">
            Modo consulta
          </Badge>
        )}
      </div>

      {/* Filter bar */}
      <search className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-card p-3 shadow-2xs">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2.5">
          <div className="relative min-w-[240px] flex-1 max-w-md">
            <SearchIcon
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
            />
            <Input
              ref={searchInputRef}
              type="search"
              aria-label="Buscar producto o escanear código de barras"
              placeholder="Buscar por nombre o código de barras..."
              autoComplete="off"
              autoCorrect="off"
              spellCheck={false}
              value={searchInput}
              onChange={(e) => {
                setSearchInput(e.target.value)
                if (scannedNotFoundCode) setScannedNotFoundCode(null)
              }}
              className="pr-16 pl-9"
            />
            {searchInput ? (
              <button
                type="button"
                aria-label="Limpiar búsqueda"
                onClick={() => {
                  setSearchInput('')
                  setDebouncedSearch('')
                  setScannedNotFoundCode(null)
                  searchInputRef.current?.focus()
                }}
                className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded p-1 text-muted-foreground hover:text-foreground"
              >
                <XIcon className="size-3.5" />
              </button>
            ) : (
              <kbd
                aria-hidden="true"
                className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[10px] font-medium text-muted-foreground"
              >
                F2
              </kbd>
            )}
          </div>

          <Select
            items={categoryFilterItems}
            value={categoryFilter}
            onValueChange={(val) => {
              setCategoryFilter(val)
              setPage(1)
            }}
          >
            <SelectTrigger
              aria-label="Filtrar por categoría"
              className="w-48 bg-background/50"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {categoryFilterItems.map((item) => (
                  <SelectItem key={item.value ?? '__all__'} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>

          <Select
            items={PRODUCT_SORT_OPTIONS}
            value={sortOrder}
            onValueChange={(val) => {
              if (val) {
                setSortOrder(val)
                setPage(1)
              }
            }}
          >
            <SelectTrigger
              aria-label="Ordenar productos"
              className="w-48 bg-background/50"
            >
              <ArrowUpDownIcon
                aria-hidden="true"
                className="text-muted-foreground"
              />
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {PRODUCT_SORT_OPTIONS.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </div>

        <ToggleGroup
          aria-label="Filtrar por estado"
          value={[statusFilter]}
          onValueChange={(vals) => {
            const next = vals[0] as StatusFilter | undefined
            if (next) {
              setStatusFilter(next)
              setPage(1)
            }
          }}
          spacing={1}
        >
          <ToggleGroupItem value="all" size="sm">
            Todos
          </ToggleGroupItem>
          <ToggleGroupItem value="active" size="sm">
            Activos
          </ToggleGroupItem>
          <ToggleGroupItem value="inactive" size="sm">
            Inactivos
          </ToggleGroupItem>
        </ToggleGroup>
      </search>

      {/* Main Table / States */}
      <div className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
        {isError ? (
          <div className="flex flex-col items-center gap-3 px-6 py-14 text-center">
            <p className="text-sm font-semibold text-destructive">
              No pudimos cargar el catálogo.
            </p>
            <Button variant="outline" size="sm" onClick={() => refetch()}>
              Reintentar
            </Button>
          </div>
        ) : isLoading ? (
          <div className="flex flex-col gap-3 p-4">
            {Array.from({ length: 6 }).map((_, idx) => (
              <Skeleton key={idx} className="h-12 w-full rounded-lg" />
            ))}
          </div>
        ) : products.length === 0 ? (
          <div className="flex flex-col items-center gap-4 px-6 py-14 text-center">
            {page > 1 && total > 0 ? (
              <>
                <EmptySearchIllustration />
                <div className="flex flex-col gap-1">
                  <h2 className="text-base font-bold text-foreground">
                    Esta página ya no tiene productos
                  </h2>
                  <p className="max-w-sm text-xs text-muted-foreground">
                    El catálogo ahora tiene {totalPages}{' '}
                    {totalPages === 1 ? 'página' : 'páginas'}.
                  </p>
                </div>
                <Button
                  size="sm"
                  onClick={() => setPage(totalPages)}
                >
                  Ir a la página {totalPages}
                </Button>
              </>
            ) : !hasActiveFilters ? (
              <>
                <EmptyCatalogIllustration />
                <div className="flex flex-col gap-1">
                  <h2 className="font-hand text-3xl font-bold text-monte">
                    ¡Estrena tu catálogo!
                  </h2>
                  <p className="max-w-sm text-sm text-muted-foreground">
                    Crea tu primer producto con su precio en pesos y
                    presentaciones para empezar a vender.
                  </p>
                </div>
                {canEdit && (
                  <div className="flex flex-wrap items-center justify-center gap-2">
                    <Button
                      onClick={() =>
                        setDrawerState({ open: true, mode: 'create' })
                      }
                    >
                      <PlusIcon data-icon="inline-start" />
                      Crear primer producto
                    </Button>
                    <Button
                      variant="outline"
                      nativeButton={false}
                      render={<Link to="/catalogo/importar" />}
                    >
                      <UploadIcon data-icon="inline-start" />
                      Importar Excel o CSV
                    </Button>
                  </div>
                )}
              </>
            ) : (
              <>
                <EmptySearchIllustration />
                <div className="flex flex-col gap-1">
                  <h2 className="text-base font-bold text-foreground">
                    {scannedNotFoundCode
                      ? 'Este código es nuevo'
                      : debouncedSearch
                        ? `No encontramos "${debouncedSearch}"`
                        : 'No hay productos con estos filtros'}
                  </h2>
                  <p className="max-w-sm text-xs text-muted-foreground">
                    {scannedNotFoundCode
                      ? `El código ${scannedNotFoundCode} aún no está registrado en tu catálogo.`
                      : 'Prueba otro término o crea un producto nuevo ahora mismo.'}
                  </p>
                </div>
                <div className="flex flex-wrap items-center justify-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setSearchInput('')
                      setDebouncedSearch('')
                      setCategoryFilter(null)
                      setStatusFilter('active')
                      setScannedNotFoundCode(null)
                    }}
                  >
                    Limpiar filtros
                  </Button>
                  {canEdit && (
                    <Button
                      size="sm"
                      onClick={() =>
                        setDrawerState({
                          open: true,
                          mode: 'create',
                          ...(scannedNotFoundCode
                            ? { initialBarcode: scannedNotFoundCode }
                            : debouncedSearch
                              ? { initialName: debouncedSearch }
                              : {}),
                        })
                      }
                    >
                      <PlusIcon data-icon="inline-start" />
                      {scannedNotFoundCode
                        ? 'Crear producto con este código'
                        : 'Crear este producto'}
                    </Button>
                  )}
                </div>
              </>
            )}
          </div>
        ) : (
          <>
            {totalPages > 1 && (
              <PaginationBar
                page={page}
                totalPages={totalPages}
                total={total}
                isFetching={isFetching}
                isLoading={isLoading}
                onPageChange={setPage}
                position="top"
              />
            )}

            <div
              tabIndex={0}
              role="region"
              aria-label="Tabla de productos del catálogo"
              className="overflow-x-auto"
            >
              <table
                ref={tableRef}
                className="w-full border-separate border-spacing-0 text-sm"
              >
                <caption className="sr-only">
                  Productos del catálogo con categoría, presentaciones y precio
                  de venta en COP
                </caption>
                <thead>
                  <tr className="border-b border-border bg-background/60 text-left text-xs font-semibold text-muted-foreground">
                    <th scope="col" className="border-b border-border px-4 py-2.5">
                      Producto
                    </th>
                    <th
                      scope="col"
                      className="hidden border-b border-border px-3 py-2.5 sm:table-cell"
                    >
                      Categoría
                    </th>
                    <th
                      scope="col"
                      className="hidden border-b border-border px-3 py-2.5 md:table-cell"
                    >
                      Presentaciones
                    </th>
                    <th
                      scope="col"
                      className="border-b border-border px-4 py-2.5 text-right pr-6"
                    >
                      Precio
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {products.map((product) => {
                    const anchor = pickAnchorPresentation(product)
                    const isSelected = selectedProductId === product.id
                    const categoryName = product.category_id
                      ? categoryMap.get(product.category_id)
                      : null

                    return (
                      <tr
                        key={product.id}
                        className="k-row group cursor-pointer border-b border-border/60"
                        data-selected={isSelected || undefined}
                        onClick={() =>
                          setDrawerState({
                            open: true,
                            mode: 'edit',
                            productId: product.id,
                          })
                        }
                      >
                        <td className="relative h-[53px] border-b border-border/60 px-4 py-2 align-middle">
                          <RowRope w={tableWidth} h={53} />
                          <div className="flex items-center gap-2">
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                setDrawerState({
                                  open: true,
                                  mode: 'edit',
                                  productId: product.id,
                                })
                              }}
                              className="truncate text-left font-semibold text-foreground transition-colors group-hover:text-monte group-data-selected:text-monte focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
                            >
                              {product.name}
                            </button>
                            {!product.is_active && (
                              <Badge
                                variant="secondary"
                                className="shrink-0 text-[10px]"
                              >
                                Inactivo
                              </Badge>
                            )}
                          </div>
                        </td>

                        <td className="hidden h-[53px] border-b border-border/60 px-3 py-2 align-middle text-xs text-muted-foreground sm:table-cell">
                          {categoryName ?? 'Sin categoría'}
                        </td>

                        <td className="hidden h-[53px] border-b border-border/60 px-3 py-2 align-middle text-xs text-muted-foreground md:table-cell">
                          {product.presentations.length === 0 ? (
                            <span>0 · {getBaseUnitShortLabel(product.base_unit)}</span>
                          ) : product.presentations.length === 1 ? (
                            <span>{product.presentations[0].name}</span>
                          ) : (
                            <span className="tabular-nums">
                              {product.presentations.length} presentaciones
                            </span>
                          )}
                        </td>

                        <td className="h-[53px] border-b border-border/60 px-4 py-2 pr-6 text-right align-middle">
                          {anchor ? (
                            <div className="inline-flex items-center justify-end gap-1.5">
                              {product.presentations.filter((p) => p.is_active)
                                .length > 1 && (
                                <span className="text-[11px] text-muted-foreground">
                                  desde
                                </span>
                              )}
                              <QuickPricePopover
                                productName={product.name}
                                presentation={anchor}
                                canEdit={canEdit}
                                onOpenChange={(open) =>
                                  setQuickPriceOpenId(open ? product.id : null)
                                }
                                onSaved={async () => {
                                  await refetch()
                                }}
                              />
                            </div>
                          ) : (
                            <Badge className="border border-maiz/60 bg-paper-note text-maiz-ink hover:bg-paper-note">
                              Falta precio
                            </Badge>
                          )}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>

            <PaginationBar
              page={page}
              totalPages={totalPages}
              total={total}
              isFetching={isFetching}
              isLoading={isLoading}
              onPageChange={setPage}
              position="bottom"
            />
          </>
        )}
      </div>

      {/* Unified 540px right Sheet drawer */}
      <ProductDrawer
        state={drawerState}
        categories={categories}
        canEdit={canEdit}
        canViewKardex={
          user?.role === 'owner' ||
          user?.role === 'admin' ||
          user?.role === 'warehouse'
        }
        onClose={() => setDrawerState({ open: false })}
        onChangeState={setDrawerState}
        onMutated={async () => {
          const refreshed = await refetch()
          const nextTotal = refreshed.data?.total ?? 0
          const nextTotalPages = Math.max(1, Math.ceil(nextTotal / PAGE_SIZE))
          if (page > nextTotalPages) {
            setPage(nextTotalPages)
          }
        }}
      />
    </div>
  )
}
