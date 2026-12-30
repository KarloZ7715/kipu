import { useGetIdentity } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
} from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { RowRope } from '@/components/brand/row-rope'
import { AdjustStockDialog } from '@/components/inventory/adjust-stock-dialog'
import { ConnectionErrorIllustration } from '@/components/brand/connection-error-illustration'
import {
  EmptyKardexIllustration,
  NoMatchKardexIllustration,
} from '@/components/inventory/kardex-illustrations'
import { CostAdjustmentDialog } from '@/components/inventory/cost-adjustment-dialog'
import { PurchaseDetailSheet } from '@/components/inventory/purchase-detail-sheet'
import { RestrictedAccess } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { dateInColombia, todayInColombia } from '@/lib/dates'
import {
  buildEmptyFilterMessage,
  COST_TYPES,
  formatCostPair,
  formatLongDay,
  formatMarginDay,
  formatPlural,
  formatQuantityParts,
  formatShortDay,
  formatTimeInColombia,
  formatUnitCostParts,
  getBaseUnitLongLabel,
  getDateFilterLabel,
  getDatePresets,
  INBOUND_TYPES,
  isMovementType,
  isValidUuid,
  MOVEMENT_TYPES,
  OUTBOUND_TYPES,
  parseQtyToMilli,
  parseValidCalendarDate,
  REASON_LABELS,
  significantDecimals,
  sumQtyStrings,
} from '@/lib/kardex'
import { type BaseUnit, getBaseUnitShortLabel } from '@/lib/money'
import type { Principal } from '@/providers/auth-provider'
import {
  getProductBatches,
  getProductMovements,
  type KardexBalance,
  type KardexMovement,
  type KardexMovementType,
} from '@/providers/inventory-provider'

const PAGE_SIZE = 50
const MAX_PAGE = 100_000
const ALL_TYPES_VALUE = '__all__'

const TYPE_SELECT_ITEMS = [
  { value: ALL_TYPES_VALUE, label: 'Todos los movimientos' },
  ...INBOUND_TYPES.map((t) => ({ value: t.value, label: t.label })),
  ...OUTBOUND_TYPES.map((t) => ({ value: t.value, label: t.label })),
  ...COST_TYPES.map((t) => ({ value: t.value, label: t.label })),
]

type LocationSummary = {
  locationId: string
  locationName: string
  quantity: string
}

function QuantityCell({
  raw,
  places,
  sign = false,
}: {
  raw: string
  places: number
  sign?: boolean
}) {
  const parts = formatQuantityParts(raw, { places, sign })
  return (
    <>
      {parts.sign && <span className="kx-sg">{parts.sign}</span>}
      {parts.value}
      {parts.pad && (
        <span className="kx-pad" aria-hidden="true">
          {parts.pad}
        </span>
      )}
    </>
  )
}

function CostValue({ raw }: { raw: string }) {
  const { whole, cents } = formatUnitCostParts(raw)
  return (
    <>
      {whole}
      <span className="text-muted-foreground">{cents}</span>
    </>
  )
}

function MissingAvgCostNote() {
  const noteId = useId()
  return (
    <Popover>
      <PopoverTrigger
        aria-describedby={noteId}
        onClick={(e) => e.stopPropagation()}
        className="-my-2 cursor-pointer border-0 bg-transparent py-2 text-muted-foreground underline decoration-dotted underline-offset-[3px] hover:text-foreground"
      >
        Sin dato
      </PopoverTrigger>
      <PopoverContent
        id={noteId}
        side="top"
        align="end"
        sideOffset={8}
        onClick={(e) => e.stopPropagation()}
        className="w-64 rounded-[9px_7px_10px_6px] border-[#E2CF97] bg-paper-note px-3.5 py-2.5 text-left text-foreground shadow-md"
      >
        <p className="font-hand text-[21px] leading-6 font-bold text-maiz-ink">
          Registro antiguo
        </p>
        <p className="mt-0.5 text-[12.5px] leading-[17px] text-foreground/90">
          En esa fecha Kipu todavía no guardaba el costo promedio y no se pudo
          reconstruir.
        </p>
      </PopoverContent>
    </Popover>
  )
}

function CostChange({ cost }: { cost: NonNullable<KardexMovement['cost']> }) {
  const { avg_cost_before: before, avg_cost_after: after } = cost
  if (after === null) return <MissingAvgCostNote />
  if (before === null) return <CostValue raw={after} />
  const pair = formatCostPair(before, after)
  return (
    <span className="whitespace-nowrap">
      <span className="text-muted-foreground">
        <span className="sr-only">Antes </span>
        {pair.before}
      </span>{' '}
      <span aria-hidden="true" className="text-muted-foreground">
        →
      </span>{' '}
      <strong className="font-bold text-foreground">
        <span className="sr-only">Ahora </span>
        {pair.after}
      </strong>
    </span>
  )
}

function ReasonNote({ text }: { text: string }) {
  const pRef = useRef<HTMLParagraphElement | null>(null)
  const [expanded, setExpanded] = useState(false)
  const [overflows, setOverflows] = useState(false)

  useEffect(() => {
    const el = pRef.current
    if (!el || expanded) return

    const check = () => {
      const lineHeight = Number.parseFloat(getComputedStyle(el).lineHeight)
      const threshold = Number.isFinite(lineHeight) ? lineHeight / 2 : 10
      setOverflows(el.scrollHeight - el.clientHeight >= threshold)
    }

    const raf = window.requestAnimationFrame(check)
    const observer = new ResizeObserver(check)
    observer.observe(el)
    document.fonts?.ready.then(check)
    return () => {
      window.cancelAnimationFrame(raf)
      observer.disconnect()
    }
  }, [text, expanded])

  return (
    <div className="kx-note-hand">
      <p ref={pRef} className="kx-reason" data-clamp={expanded ? undefined : ''}>
        {text}
      </p>
      {(overflows || expanded) && (
        <button
          type="button"
          className="kx-more"
          aria-expanded={expanded}
          onClick={(e) => {
            e.stopPropagation()
            setExpanded((prev) => !prev)
          }}
        >
          {expanded ? 'Mostrar menos' : 'Leer todo'}
        </button>
      )}
    </div>
  )
}

type KardexMovementRowProps = {
  m: KardexMovement
  dayLabel: string
  marginDate: string
  unitShort: string
  places: number
  canSeeCosts: boolean
  showingAllSedes: boolean
  selected: boolean
  lotCode?: string
  onOpenPurchase: (purchaseId: string, movementId: string) => void
}

function KardexMovementRow({
  m,
  dayLabel,
  marginDate,
  unitShort,
  places,
  canSeeCosts,
  showingAllSedes,
  selected,
  lotCode,
  onOpenPurchase,
}: KardexMovementRowProps) {
  const meta = MOVEMENT_TYPES[m.type]
  const isIn = meta.dir === 'in'
  const isOut = meta.dir === 'out' || meta.dir === 'loss'
  const isReversal = m.type === 'purchase_reversal'
  const isCostAdjustment = m.type === 'cost_adjustment'
  const fromPurchase =
    m.source?.type === 'purchase' || m.source?.type === 'purchase_reversal'
  // A reversal's source.id is the reversal's, not the purchase's.
  const purchaseId =
    m.source?.purchase_id ??
    (m.source?.type === 'purchase' ? m.source.id : null)
  const canOpenPurchase = Boolean(canSeeCosts && purchaseId)

  const facts = [
    m.source?.type === 'count' ? 'Conteo físico' : null,
    m.source?.type === 'sale_return' && m.type === 'writeoff'
      ? 'Devolución de cliente'
      : null,
    m.reason_code ? REASON_LABELS[m.reason_code] : null,
    m.authorized_by_name ? `Aprobó: ${m.authorized_by_name}` : null,
  ].filter(Boolean)

  const rowRef = useRef<HTMLTableRowElement | null>(null)
  const [rowSize, setRowSize] = useState({ w: 0, h: 0 })

  useEffect(() => {
    if (!canOpenPurchase) return
    const el = rowRef.current
    if (!el) return
    const measure = () => setRowSize({ w: el.offsetWidth, h: el.offsetHeight })
    const raf = window.requestAnimationFrame(measure)
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => {
      window.cancelAnimationFrame(raf)
      observer.disconnect()
    }
  }, [canOpenPurchase])

  const openPurchase = () => {
    if (canOpenPurchase && purchaseId) {
      onOpenPurchase(purchaseId, m.id)
    }
  }

  const handleRowClick = (e: React.MouseEvent<HTMLTableRowElement>) => {
    if (!canOpenPurchase) return
    const target = e.target as HTMLElement | null
    if (target?.closest('button, a, [role="dialog"]')) return
    openPurchase()
  }

  return (
    <tr
      ref={rowRef}
      role="row"
      data-movement-id={m.id}
      data-dir={meta.dir}
      data-type={m.type}
      data-selected={selected ? '' : undefined}
      className={canOpenPurchase ? 'kx-mv k-row' : 'kx-mv'}
      onClick={canOpenPurchase ? handleRowClick : undefined}
    >
      <td role="cell" className="kx-when">
        {canOpenPurchase && <RowRope w={rowSize.w} h={rowSize.h} />}
        <div className="kx-when-in">
          <span className="kx-date" title={dayLabel}>
            {marginDate}
          </span>
          <span>{formatTimeInColombia(m.created_at)}</span>
          <span className="kx-by-in">{m.created_by_name}</span>
        </div>
      </td>

      <td role="cell" className="kx-what">
        <div className="kx-what-in">
          <span className="kx-kind">
            {m.source?.type === 'supplier_return'
              ? 'Devolución'
              : (meta.rowLabel ?? meta.label)}
          </span>
          {showingAllSedes && (
            <span className="kx-sede-in">{m.location_name}</span>
          )}
          {lotCode && <span className="kx-code ml-1.5">{lotCode}</span>}
          {m.source && fromPurchase ? (
            <div className="kx-detail">
              {canOpenPurchase ? (
                <button
                  type="button"
                  data-open-purchase
                  aria-haspopup="dialog"
                  className="kx-inv kx-inv-btn"
                  onClick={(e) => {
                    e.stopPropagation()
                    openPurchase()
                  }}
                >
                  {m.source.number ? (
                    <>
                      Factura{' '}
                      <span className="kx-code">{m.source.number}</span>
                    </>
                  ) : (
                    'Compra sin factura'
                  )}
                </button>
              ) : (
                <span className="kx-inv">
                  {m.source.number ? (
                    <>
                      Factura{' '}
                      <span className="kx-code">{m.source.number}</span>
                    </>
                  ) : (
                    'Compra sin factura'
                  )}
                </span>
              )}
              {m.source.party_name && (
                <span className="kx-party" title={m.source.party_name}>
                  {m.source.party_name}
                </span>
              )}
            </div>
          ) : m.source?.type === 'catalog_import' ? (
            <div className="kx-detail">Importado con el catálogo</div>
          ) : m.reason ? (
            <ReasonNote text={m.reason} />
          ) : null}
          {isReversal && m.reason ? <ReasonNote text={m.reason} /> : null}
          {facts.length > 0 && (
            <div className="kx-detail">{facts.join(' · ')}</div>
          )}
        </div>
      </td>

      {showingAllSedes && (
        <td role="cell" className="kx-sede-c">
          {m.location_name}
        </td>
      )}

      <td role="cell" className="kx-r kx-in">
        {isIn ? (
          <QuantityCell raw={m.quantity_delta} places={places} sign />
        ) : null}
      </td>

      <td role="cell" className="kx-r kx-out">
        {isOut ? (
          <QuantityCell raw={m.quantity_delta} places={places} sign />
        ) : null}
      </td>

      <td role="cell" className="kx-r kx-left">
        <QuantityCell raw={m.balance_after} places={places} />
      </td>

      {canSeeCosts &&
        (isCostAdjustment ? (
          <td role="cell" colSpan={2} className="kx-r kx-avg kx-adj">
            {m.cost ? <CostChange cost={m.cost} /> : null}
          </td>
        ) : (
          <>
            <td role="cell" className="kx-r kx-cpu" data-unit={unitShort}>
              {(isIn || isReversal) && m.cost ? (
                <CostValue raw={m.cost.unit_cost} />
              ) : null}
            </td>
            <td role="cell" className="kx-r kx-avg">
              {m.cost ? (
                m.cost.avg_cost_after === null ? (
                  <MissingAvgCostNote />
                ) : (
                  <CostValue raw={m.cost.avg_cost_after} />
                )
              ) : null}
            </td>
          </>
        ))}

      <td role="cell" className="kx-by">
        {m.created_by_name}
      </td>
    </tr>
  )
}

export function ProductKardexPage() {
  const { productId } = useParams<{ productId: string }>()
  const [searchParams, setSearchParams] = useSearchParams()
  const { data: user } = useGetIdentity<Principal>()

  const canAccess =
    user?.role === 'owner' ||
    user?.role === 'admin' ||
    user?.role === 'warehouse'
  const canSeeCosts = user?.role === 'owner' || user?.role === 'admin'

  const todayYmd = todayInColombia()
  const rawDateFrom = searchParams.get('date_from')
  const rawDateTo = searchParams.get('date_to')
  const dateFrom = parseValidCalendarDate(rawDateFrom)
  const dateTo = parseValidCalendarDate(rawDateTo)
  const rawType = searchParams.get('type') ?? ''
  const typeFilter: KardexMovementType | '' = isMovementType(rawType)
    ? rawType
    : ''
  const rawLocation = searchParams.get('location') ?? ''
  const locationFilter = isValidUuid(rawLocation) ? rawLocation : ''
  const rawPage = Number(searchParams.get('page') ?? '1')
  const page =
    Number.isInteger(rawPage) && rawPage >= 1 && rawPage <= MAX_PAGE
      ? rawPage
      : 1
  const rawCompra = searchParams.get('compra')
  const compraParam = isValidUuid(rawCompra) ? rawCompra : null

  const [selectedMovementId, setSelectedMovementId] = useState<string | null>(
    null,
  )
  const [datesOpen, setDatesOpen] = useState(false)
  const [adjustOpen, setAdjustOpen] = useState(false)
  const [stockOpen, setStockOpen] = useState(false)
  const [fromDraft, setFromDraft] = useState(dateFrom)
  const [toDraft, setToDraft] = useState(dateTo)
  const ledgerRef = useRef<HTMLDivElement | null>(null)
  const datesBtnRef = useRef<HTMLButtonElement | null>(null)
  const lastOpenedMovementRef = useRef<string | null>(null)

  const handleDatesOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      setFromDraft(dateFrom)
      setToDraft(dateTo)
    }
    setDatesOpen(nextOpen)
  }

  const updateParams = (
    patch: Record<string, string | null>,
    options: { replace?: boolean } = {},
  ) => {
    const next = new URLSearchParams(searchParams)
    for (const [k, v] of Object.entries(patch)) {
      if (!v) next.delete(k)
      else next.set(k, v)
    }
    setSearchParams(next, { replace: options.replace ?? true })
  }

  const updateFilters = (patch: Record<string, string | null>) => {
    updateParams({ ...patch, page: null })
  }

  const focusDatesOrLedger = () => {
    window.requestAnimationFrame(() => {
      if (datesBtnRef.current) {
        datesBtnRef.current.focus({ preventScroll: true })
      } else {
        ledgerRef.current?.focus({ preventScroll: true })
      }
    })
  }

  // Location is where the user is standing; clearing filters keeps it.
  const clearFilters = () => {
    updateParams({
      date_from: null,
      date_to: null,
      type: null,
      page: null,
    })
    setFromDraft('')
    setToDraft('')
    setDatesOpen(false)
    focusDatesOrLedger()
  }

  const resetAllFilters = () => {
    updateParams({
      date_from: null,
      date_to: null,
      type: null,
      location: null,
      page: null,
    })
    setFromDraft('')
    setToDraft('')
    setDatesOpen(false)
    focusDatesOrLedger()
  }

  const commitDateDraft = (field: 'date_from' | 'date_to', raw: string) => {
    if (!raw) {
      updateFilters({ [field]: null })
      return
    }
    const valid = parseValidCalendarDate(raw)
    if (!valid) {
      if (field === 'date_from') setFromDraft(dateFrom)
      else setToDraft(dateTo)
      return
    }
    if (field === 'date_from' && dateTo && valid > dateTo) {
      setToDraft(valid)
      updateFilters({ date_from: valid, date_to: valid })
      return
    }
    if (field === 'date_to' && dateFrom && valid < dateFrom) {
      setFromDraft(valid)
      updateFilters({ date_from: valid, date_to: valid })
      return
    }
    updateFilters({ [field]: valid })
  }

  const hasReversedDates = Boolean(dateFrom && dateTo && dateFrom > dateTo)

  const queryParams = {
    ...(locationFilter ? { location_id: locationFilter } : {}),
    ...(typeFilter ? { type: typeFilter } : {}),
    ...(dateFrom ? { date_from: dateFrom } : {}),
    ...(dateTo ? { date_to: dateTo } : {}),
    limit: PAGE_SIZE,
    offset: (page - 1) * PAGE_SIZE,
  }

  const { data, isLoading, isError, error, refetch } = useQuery({
    queryKey: ['product-kardex', productId, queryParams],
    queryFn: () => getProductMovements(productId!, queryParams),
    enabled: Boolean(productId && canAccess && !hasReversedDates),
    placeholderData: undefined,
    retry: false,
  })

  const errorStatus =
    error && typeof error === 'object' && 'statusCode' in error
      ? (error as { statusCode?: number }).statusCode
      : undefined
  const isNotFound = errorStatus === 404

  const batchesQuery = useQuery({
    queryKey: ['product-batches', productId],
    queryFn: () => getProductBatches(productId!),
    enabled: Boolean(canAccess && productId && !isNotFound),
    retry: false,
  })
  const lotCodes = new Map(
    batchesQuery.data?.batches.map((b) => [b.batch_id, b.lot_code]),
  )
  // ?baja=1 comes from a sale that found only expired stock. The dialog opens
  // only once the lots show an expired one; otherwise the parameter is dropped.
  const writeOffAsked = searchParams.get('baja') === '1'
  const expiredLots =
    writeOffAsked && canAccess
      ? (batchesQuery.data?.batches.filter(
          (b) => b.batch_id && b.is_expired && parseQtyToMilli(b.quantity) > 0n,
        ) ?? [])
      : []
  const foundLot =
    expiredLots.find((b) => b.location_id === locationFilter) ?? expiredLots[0]
  // Kept while the dialog is open, though a refetch may no longer show the lot.
  // It stays closed until the URL drops the parameter.
  const [writeOff, setWriteOff] = useState<{
    lot: NonNullable<typeof foundLot>
    open: boolean
  }>()
  if (foundLot && !writeOff) setWriteOff({ lot: foundLot, open: true })
  if (!writeOffAsked && writeOff && !writeOff.open) setWriteOff(undefined)
  const writeOffLot = writeOff?.open ? writeOff.lot : undefined
  const nothingToWriteOff =
    writeOffAsked &&
    !writeOff &&
    !foundLot &&
    Boolean(user) &&
    (!canAccess ||
      isNotFound ||
      (!batchesQuery.isPending && !batchesQuery.isFetching))
  useEffect(() => {
    if (!nothingToWriteOff) return
    const next = new URLSearchParams(searchParams)
    next.delete('baja')
    setSearchParams(next, { replace: true })
  }, [nothingToWriteOff, searchParams, setSearchParams])
  // A failed load keeps the button, so the dialog can offer a retry.
  const canCorrectCost =
    canSeeCosts &&
    !isNotFound &&
    (batchesQuery.isError || Boolean(batchesQuery.data?.batches.length))

  // Clamp out-of-range ?page= back to the last valid page automatically.
  const totalPages = data ? Math.max(1, Math.ceil(data.total / PAGE_SIZE)) : 1
  useEffect(() => {
    if (!data || data.total === 0) return
    if (page > totalPages) {
      const next = new URLSearchParams(searchParams)
      if (totalPages <= 1) next.delete('page')
      else next.set('page', String(totalPages))
      setSearchParams(next, { replace: true })
    }
  }, [data, page, totalPages, searchParams, setSearchParams])

  // Group unfiltered balances per location for tabs and the headline count.
  const locationSummaries: LocationSummary[] = []
  if (data) {
    const byLoc = new Map<string, KardexBalance[]>()
    for (const b of data.balances) {
      const list = byLoc.get(b.location_id) ?? []
      list.push(b)
      byLoc.set(b.location_id, list)
    }
    for (const [locationId, rows] of byLoc) {
      locationSummaries.push({
        locationId,
        locationName: rows[0].location_name,
        quantity: sumQtyStrings(rows.map((r) => r.quantity)),
      })
    }
  }

  const multiLocation = locationSummaries.length > 1
  const showingAllSedes = multiLocation && !locationFilter
  const activeLocation = locationFilter
    ? locationSummaries.find((l) => l.locationId === locationFilter) ?? null
    : null

  const totalCurrentQty = data
    ? sumQtyStrings(
        (activeLocation ? [activeLocation] : locationSummaries).map(
          (l) => l.quantity,
        ),
      )
    : '0.000'

  const allLocationTotalQty = data
    ? sumQtyStrings(locationSummaries.map((l) => l.quantity))
    : '0.000'

  const decimalPlaces = data
    ? Math.max(
        ...data.balances.map((b) => significantDecimals(b.quantity)),
        ...data.items.flatMap((m) => [
          significantDecimals(m.quantity_delta),
          significantDecimals(m.balance_after),
        ]),
        significantDecimals(data.summary.total_in),
        significantDecimals(data.summary.total_out),
        data.summary.opening_balance
          ? significantDecimals(data.summary.opening_balance)
          : 0,
        data.summary.closing_balance
          ? significantDecimals(data.summary.closing_balance)
          : 0,
        0,
      )
    : 0

  const dayGroups: Array<{ day: string; rows: KardexMovement[] }> = []
  if (data) {
    for (const m of data.items) {
      const day = dateInColombia(m.created_at)
      const last = dayGroups[dayGroups.length - 1]
      if (!last || last.day !== day) {
        dayGroups.push({ day, rows: [m] })
      } else {
        last.rows.push(m)
      }
    }
  }

  const hasFilterQuery = Boolean(dateFrom || dateTo || typeFilter)
  const hasAnyScopeFilter = Boolean(hasFilterQuery || locationFilter)
  const isCompletelyEmpty = Boolean(
    data && data.total === 0 && !hasAnyScopeFilter,
  )
  const isFilteredEmpty = Boolean(data && data.total === 0 && hasAnyScopeFilter)

  const handleOpenPurchase = (purchaseId: string, movementId: string) => {
    lastOpenedMovementRef.current = movementId
    setSelectedMovementId(movementId)
    updateParams({ compra: purchaseId }, { replace: false })
  }

  const handleClosePurchase = () => {
    const returnId = lastOpenedMovementRef.current
    setSelectedMovementId(null)
    updateParams({ compra: null })
    window.requestAnimationFrame(() => {
      const btn = returnId
        ? ledgerRef.current?.querySelector<HTMLButtonElement>(
            `[data-movement-id="${returnId}"] [data-open-purchase]`,
          )
        : ledgerRef.current?.querySelector<HTMLButtonElement>(
            `tr[data-selected] [data-open-purchase]`,
          )
      if (btn) btn.focus({ preventScroll: true })
      else ledgerRef.current?.focus({ preventScroll: true })
    })
  }

  if (user && !canAccess) {
    return (
      <RestrictedAccess title="Sin acceso al kárdex">
        Solo propietario, administrador o bodega pueden consultar el historial
        de movimientos de inventario.
      </RestrictedAccess>
    )
  }

  const presets = getDatePresets(todayYmd)
  const dateLabel = getDateFilterLabel(dateFrom, dateTo, todayYmd)
  const unitShort = data ? getBaseUnitShortLabel(data.base_unit as BaseUnit) : ''
  const unitLong = data ? getBaseUnitLongLabel(data.base_unit as BaseUnit) : ''
  const firstItemIndex = (page - 1) * PAGE_SIZE + 1

  const colSpanCount = (canSeeCosts ? 8 : 6) + (showingAllSedes ? 1 : 0)

  const rangeText = dateFrom || dateTo ? dateLabel : ''
  const summaryTitle = typeFilter
    ? `Solo ${MOVEMENT_TYPES[typeFilter].noneLabel}${
        rangeText
          ? `, ${rangeText.charAt(0).toLowerCase()}${rangeText.slice(1)}`
          : ''
      }`
    : rangeText || 'Todo el historial'

  const summarySub = data
    ? `${formatPlural(data.total, 'movimiento', 'movimientos')}${
        typeFilter && data.total > 1 ? '. Entre uno y otro hubo más' : ''
      }`
    : ''

  const summaryTotalInMilli = data
    ? parseQtyToMilli(data.summary.total_in)
    : 0n
  const summaryTotalOutMilli = data
    ? parseQtyToMilli(data.summary.total_out)
    : 0n
  const summaryAvgCost =
    data &&
    canSeeCosts &&
    !typeFilter &&
    !showingAllSedes &&
    page === 1 &&
    // Each lot has its own average, so require a confirmed non-lot product.
    Boolean(batchesQuery.data && !batchesQuery.data.requires_lot) &&
    data.items[0]?.cost?.avg_cost_after
      ? data.items[0].cost.avg_cost_after
      : null

  const showPriorRow = Boolean(
    data &&
      dateFrom &&
      data.summary.opening_balance !== null &&
      page >= totalPages,
  )

  const whereText =
    !multiLocation
      ? ''
      : activeLocation
        ? ` en ${activeLocation.locationName}`
        : ` entre ${locationSummaries.length} sedes`

  const isInvalidFilterError = hasReversedDates || errorStatus === 422

  return (
    <div className="mx-auto max-w-[1360px] px-4 py-4 sm:px-6 lg:px-7">
      {/* Header + filters share one band on desktop */}
      <div className="mb-3 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
        <div className="min-w-0">
          <Link
            to="/catalogo/productos"
            className="-ml-1 inline-flex items-center gap-1 rounded px-1 py-1 text-[13px] font-semibold text-monte hover:underline hover:underline-offset-[3px]"
          >
            <ChevronLeftIcon className="size-3.5" aria-hidden="true" />
            Productos
          </Link>

          <h1 className="text-[22px] leading-7 font-extrabold tracking-[-0.025em] text-balance text-foreground">
            <span className="font-medium text-muted-foreground">
              Kárdex de{' '}
            </span>
            {isLoading ? (
              <Skeleton className="inline-block h-5 w-48 align-middle" />
            ) : data ? (
              data.product_name
            ) : (
              <span className="font-medium text-muted-foreground">
                producto
              </span>
            )}
          </h1>

          {data && !isCompletelyEmpty && (
            <p className="kx-hay">
              Hay{' '}
              <b>
                {formatQuantityParts(totalCurrentQty).text}
                <svg
                  viewBox="0 0 64 8"
                  preserveAspectRatio="none"
                  fill="none"
                  aria-hidden="true"
                >
                  <path
                    className="kx-stroke"
                    pathLength={1}
                    style={
                      {
                        '--dur': '320ms',
                        '--delay': '120ms',
                      } as React.CSSProperties
                    }
                    d="M2 5 C16 2.4 34 3 62 3.6"
                  />
                </svg>
              </b>{' '}
              <span>
                {unitLong}
                {whereText}
              </span>
            </p>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {/* Filters */}
          {!isCompletelyEmpty && !isNotFound && (
            <search
              aria-label="Filtrar movimientos"
              className="flex flex-wrap items-center gap-2"
            >
              {hasFilterQuery && data && data.total > 0 && (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={clearFilters}
                  className="h-10 px-2.5 text-sm font-semibold text-monte hover:bg-monte-tint hover:text-monte"
                >
                  Limpiar filtros
                </Button>
              )}

              <Popover open={datesOpen} onOpenChange={handleDatesOpenChange}>
                <PopoverTrigger
                  ref={datesBtnRef}
                  className="kx-pick-btn"
                  data-on={dateFrom || dateTo ? '' : undefined}
                >
                  <span>{dateLabel}</span>
                  <ChevronDownIcon
                    className="size-3.5 text-muted-foreground"
                    aria-hidden="true"
                  />
                </PopoverTrigger>
                <PopoverContent
                  align="end"
                  sideOffset={6}
                  className="w-[316px] rounded-xl p-1.5"
                >
                  <div className="grid grid-cols-2 gap-0.5">
                    {presets.map((preset) => {
                      const active =
                        preset.from === dateFrom && preset.to === dateTo
                      return (
                        <button
                          key={preset.label}
                          type="button"
                          aria-pressed={active}
                          onClick={() => {
                            setFromDraft(preset.from)
                            setToDraft(preset.to)
                            setDatesOpen(false)
                            updateFilters({
                              date_from: preset.from || null,
                              date_to: preset.to || null,
                            })
                          }}
                          className={`flex items-center justify-between gap-1 rounded-md px-2.5 py-2 text-left text-sm whitespace-nowrap transition-colors hover:bg-background ${
                            active
                              ? 'font-bold text-monte'
                              : 'font-medium text-foreground'
                          }`}
                        >
                          <span>{preset.label}</span>
                          {active && (
                            <CheckIcon
                              className="size-4 text-monte"
                              aria-hidden="true"
                            />
                          )}
                        </button>
                      )
                    })}
                  </div>
                  <div className="mt-1.5 grid grid-cols-2 gap-2 border-t border-border/60 p-2.5">
                    <label className="text-xs font-semibold text-foreground/80">
                      Desde
                      <input
                        type="date"
                        value={fromDraft}
                        max={toDraft || todayYmd}
                        onChange={(e) => {
                          const val = e.target.value
                          setFromDraft(val)
                          if (!val || parseValidCalendarDate(val)) {
                            commitDateDraft('date_from', val)
                          }
                        }}
                        onBlur={(e) => commitDateDraft('date_from', e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            commitDateDraft('date_from', e.currentTarget.value)
                          }
                        }}
                        className="mt-1 block h-9 w-full rounded-md border border-border bg-card px-2 text-[13px] font-normal text-foreground"
                      />
                    </label>
                    <label className="text-xs font-semibold text-foreground/80">
                      Hasta
                      <input
                        type="date"
                        value={toDraft}
                        min={fromDraft || undefined}
                        max={todayYmd}
                        onChange={(e) => {
                          const val = e.target.value
                          setToDraft(val)
                          if (!val || parseValidCalendarDate(val)) {
                            commitDateDraft('date_to', val)
                          }
                        }}
                        onBlur={(e) => commitDateDraft('date_to', e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            commitDateDraft('date_to', e.currentTarget.value)
                          }
                        }}
                        className="mt-1 block h-9 w-full rounded-md border border-border bg-card px-2 text-[13px] font-normal text-foreground"
                      />
                    </label>
                  </div>
                </PopoverContent>
              </Popover>

              <Select
                value={typeFilter || ALL_TYPES_VALUE}
                items={TYPE_SELECT_ITEMS}
                onValueChange={(value) => {
                  updateFilters({
                    type: !value || value === ALL_TYPES_VALUE ? null : value,
                  })
                }}
              >
                <SelectTrigger
                  aria-label="Tipo de movimiento"
                  data-on={typeFilter ? '' : undefined}
                  className="kx-select-trigger w-[196px]"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end" alignItemWithTrigger={false}>
                  <SelectGroup>
                    <SelectItem value={ALL_TYPES_VALUE}>
                      Todos los movimientos
                    </SelectItem>
                  </SelectGroup>
                  <SelectGroup>
                    <SelectLabel>Entradas</SelectLabel>
                    {INBOUND_TYPES.map((t) => (
                      <SelectItem key={t.value} value={t.value}>
                        {t.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                  <SelectGroup>
                    <SelectLabel>Salidas</SelectLabel>
                    {OUTBOUND_TYPES.map((t) => (
                      <SelectItem key={t.value} value={t.value}>
                        {t.filterHint ? `${t.label} (${t.filterHint})` : t.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                  <SelectGroup>
                    <SelectLabel>Costos</SelectLabel>
                    {COST_TYPES.map((t) => (
                      <SelectItem key={t.value} value={t.value}>
                        {t.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </search>
          )}
          {canAccess && !isNotFound && (
            <Button
              variant="outline"
              className="h-10"
              onClick={() => setStockOpen(true)}
            >
              Ajustar stock
            </Button>
          )}
          {canCorrectCost && (
            <Button
              variant="outline"
              className="h-10"
              onClick={() => setAdjustOpen(true)}
            >
              Corregir costo
            </Button>
          )}
        </div>
      </div>

      {/* Multi-location folder-divider tabs */}
      {data && multiLocation && !isCompletelyEmpty && (
        <div
          className="kx-tabs"
          role="group"
          aria-label="Sede"
          data-few={locationSummaries.length < 3 ? '' : undefined}
        >
          <button
            type="button"
            className="kx-tab"
            aria-pressed={!locationFilter}
            onClick={() => updateFilters({ location: null })}
          >
            <span>Todas</span>
            <b>{formatQuantityParts(allLocationTotalQty).text}</b>
          </button>
          {locationSummaries.map((loc) => (
            <button
              key={loc.locationId}
              type="button"
              className="kx-tab"
              aria-pressed={locationFilter === loc.locationId}
              onClick={() => updateFilters({ location: loc.locationId })}
            >
              <span>{loc.locationName}</span>
              <b>{formatQuantityParts(loc.quantity).text}</b>
            </button>
          ))}
        </div>
      )}

      {/* Loading state */}
      {isLoading && (
        <div className="kx-ledger" aria-busy="true">
          <span className="sr-only" role="status">
            Cargando movimientos
          </span>
          {[38, 24, 46, 30, 26, 42].map((w, idx) => (
            <div key={idx} className="kx-sk-row" aria-hidden="true">
              <Skeleton className="h-3 w-full" />
              <Skeleton className="h-3" style={{ width: `${w}%` }} />
              <Skeleton className="h-3 w-full" />
              <Skeleton className="h-3 w-full" />
              <Skeleton className="h-3 w-full" />
            </div>
          ))}
        </div>
      )}

      {/* Error / 404 / invalid filter state */}
      {(isError || isInvalidFilterError) && !isLoading && (
        <div className="kx-ledger">
          <div className="kx-blank" role="alert">
            {isInvalidFilterError ? (
              <NoMatchKardexIllustration />
            ) : (
              <ConnectionErrorIllustration />
            )}
            <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
              {isInvalidFilterError
                ? 'Los filtros no son válidos'
                : isNotFound
                  ? 'No encontramos este producto'
                  : 'No pudimos cargar el kárdex'}
            </h2>
            <p className="mt-1 max-w-[46ch] text-sm text-muted-foreground">
              {isInvalidFilterError
                ? 'La fecha inicial no puede ser posterior a la fecha final ni tener valores fuera de rango.'
                : isNotFound
                  ? 'Puede que haya sido eliminado o no pertenezca a tu negocio.'
                  : 'Revisa tu conexión e intenta otra vez.'}
            </p>
            <div className="mt-4">
              {isInvalidFilterError ? (
                <Button variant="outline" onClick={resetAllFilters}>
                  Restablecer filtros
                </Button>
              ) : isNotFound ? (
                <Button
                  variant="outline"
                  nativeButton={false}
                  render={<Link to="/catalogo/productos" />}
                >
                  Volver a productos
                </Button>
              ) : (
                <Button variant="outline" onClick={() => refetch()}>
                  Reintentar
                </Button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Product with zero movements ever */}
      {isCompletelyEmpty && !isLoading && !isError && !isInvalidFilterError && (
        <div className="kx-ledger">
          <div className="kx-blank">
            <EmptyKardexIllustration />
            <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-monte">
              Este kárdex está en blanco
            </h2>
            <p className="mt-1 max-w-[46ch] text-sm text-muted-foreground">
              Cuando compres, vendas o ajustes este producto, cada movimiento
              queda anotado aquí.
            </p>
          </div>
        </div>
      )}

      {/* Filtered empty state */}
      {isFilteredEmpty && !isLoading && !isError && !isInvalidFilterError && (
        <div className="kx-ledger">
          <div className="kx-blank">
            <NoMatchKardexIllustration />
            <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
              {buildEmptyFilterMessage({
                type: typeFilter,
                locationName: activeLocation?.locationName ?? null,
                from: dateFrom,
                to: dateTo,
              })}
            </h2>
            <p className="mt-1 max-w-[46ch] text-sm text-muted-foreground">
              Prueba con otras fechas, otra sede u otro tipo de movimiento.
            </p>
            <div className="mt-4 flex flex-wrap justify-center gap-2">
              {hasFilterQuery && (
                <Button variant="outline" onClick={clearFilters}>
                  Limpiar filtros
                </Button>
              )}
              {locationFilter && (
                <Button
                  variant="outline"
                  onClick={() => updateFilters({ location: null })}
                >
                  Ver todas las sedes
                </Button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Active ledger table: Entró / Salió / Quedó */}
      {data &&
        data.total > 0 &&
        data.items.length > 0 &&
        !isLoading &&
        !isError &&
        !isInvalidFilterError && (
        <div
          ref={ledgerRef}
          tabIndex={0}
          role="region"
          aria-label={`Movimientos de ${data.product_name}`}
          className="kx-ledger focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
        >
          <table
            role="table"
            className="kx-table"
            data-all={showingAllSedes ? '' : undefined}
          >
            <caption className="sr-only">
              Movimientos de inventario, del más reciente al más antiguo
            </caption>

            <thead role="rowgroup">
              <tr role="row">
                <th scope="col" role="columnheader">
                  Fecha
                </th>
                <th scope="col" role="columnheader" className="kx-what">
                  Movimiento
                </th>
                {showingAllSedes && (
                  <th scope="col" role="columnheader" className="kx-sede-h">
                    Sede
                  </th>
                )}
                <th scope="col" role="columnheader" className="kx-r kx-key">
                  Entró
                </th>
                <th scope="col" role="columnheader" className="kx-r kx-key">
                  Salió
                </th>
                <th scope="col" role="columnheader" className="kx-r kx-key">
                  {showingAllSedes ? (
                    <>
                      Quedó
                      <small>en la sede</small>
                    </>
                  ) : (
                    'Quedó'
                  )}
                </th>
                {canSeeCosts && (
                  <>
                    <th scope="col" role="columnheader" className="kx-r">
                      Costo
                      <br />
                      por {unitShort}
                    </th>
                    <th scope="col" role="columnheader" className="kx-r">
                      Costo
                      <br />
                      promedio
                    </th>
                  </>
                )}
                <th scope="col" role="columnheader" className="kx-by">
                  Registró
                </th>
              </tr>
            </thead>

            {/* Period summary row powered by server summary */}
            <tbody role="rowgroup">
              <tr role="row" className="kx-sum-row">
                <th scope="row" role="rowheader" colSpan={2}>
                  <div className="kx-sum-in">
                    <strong>{summaryTitle}</strong>
                    <span role="status">{summarySub}</span>
                  </div>
                </th>
                {showingAllSedes && (
                  <td role="cell" className="kx-sede-c">
                    Todas
                  </td>
                )}
                <td role="cell" className="kx-r kx-in">
                  {summaryTotalInMilli > 0n ? (
                    <QuantityCell
                      raw={data.summary.total_in}
                      places={decimalPlaces}
                      sign
                    />
                  ) : null}
                </td>
                <td role="cell" className="kx-r kx-out">
                  {summaryTotalOutMilli > 0n ? (
                    <QuantityCell
                      raw={`-${data.summary.total_out}`}
                      places={decimalPlaces}
                      sign
                    />
                  ) : null}
                </td>
                <td role="cell" className="kx-r kx-left">
                  {data.summary.closing_balance !== null ? (
                    <QuantityCell
                      raw={data.summary.closing_balance}
                      places={decimalPlaces}
                    />
                  ) : null}
                </td>
                {canSeeCosts && (
                  <>
                    <td role="cell" className="kx-r kx-cpu" />
                    <td role="cell" className="kx-r kx-avg">
                      {summaryAvgCost ? (
                        <CostValue raw={summaryAvgCost} />
                      ) : null}
                    </td>
                  </>
                )}
                <td role="cell" className="kx-by" />
              </tr>
            </tbody>

            {/* Movement rows grouped by day in America/Bogota */}
            {dayGroups.map(({ day, rows }) => {
              const longDayLabel = formatLongDay(day, todayYmd)
              const marginDate = formatMarginDay(day, todayYmd)
              return (
                <tbody key={day} role="rowgroup">
                  <tr role="row" className="kx-day">
                    <th
                      scope="rowgroup"
                      role="rowheader"
                      colSpan={colSpanCount}
                    >
                      {longDayLabel}
                    </th>
                  </tr>
                  {rows.map((m) => (
                    <KardexMovementRow
                      key={m.id}
                      m={m}
                      dayLabel={longDayLabel}
                      marginDate={marginDate}
                      unitShort={unitShort}
                      places={decimalPlaces}
                      canSeeCosts={canSeeCosts}
                      lotCode={lotCodes.get(m.batch_id) ?? undefined}
                      showingAllSedes={showingAllSedes}
                      selected={
                        Boolean(compraParam) &&
                        (selectedMovementId === m.id ||
                          (!selectedMovementId &&
                            m.source?.type === 'purchase' &&
                            m.source.id === compraParam))
                      }
                      onOpenPurchase={handleOpenPurchase}
                    />
                  ))}
                </tbody>
              )
            })}

            {/* Prior balance row when date_from hides older movements */}
            {showPriorRow && data.summary.opening_balance !== null && (
              <tbody role="rowgroup">
                <tr role="row" className="kx-before-row">
                  <th scope="row" role="rowheader" colSpan={2}>
                    <div className="kx-before-in">
                      <span>Antes del {formatShortDay(dateFrom)}</span>
                      <button
                        type="button"
                        className="kx-link"
                        onClick={() => {
                          setFromDraft('')
                          const clearTo = dateTo === todayYmd
                          if (clearTo) setToDraft('')
                          updateFilters({
                            date_from: null,
                            ...(clearTo ? { date_to: null } : {}),
                          })
                          focusDatesOrLedger()
                        }}
                      >
                        Ver lo anterior
                      </button>
                    </div>
                  </th>
                  {showingAllSedes && (
                    <td role="cell" className="kx-sede-c">
                      Todas
                    </td>
                  )}
                  <td role="cell" className="kx-r" />
                  <td role="cell" className="kx-r" />
                  <td role="cell" className="kx-r kx-left">
                    <QuantityCell
                      raw={data.summary.opening_balance}
                      places={decimalPlaces}
                    />
                  </td>
                  {canSeeCosts && (
                    <>
                      <td role="cell" className="kx-r" />
                      <td role="cell" className="kx-r" />
                    </>
                  )}
                  <td role="cell" className="kx-by" />
                </tr>
              </tbody>
            )}
          </table>

          {totalPages > 1 && (
            <nav
              aria-label="Páginas del kárdex"
              className="flex items-center justify-between gap-3 border-t border-border px-5 py-2.5 text-[13px] tabular-nums text-muted-foreground"
            >
              <span>
                {firstItemIndex} a {Math.min(page * PAGE_SIZE, data.total)} de{' '}
                {formatPlural(data.total, 'movimiento', 'movimientos')}
              </span>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={page <= 1}
                  onClick={() => {
                    updateParams({
                      page: page - 1 <= 1 ? null : String(page - 1),
                    })
                    ledgerRef.current?.scrollIntoView({ block: 'start' })
                  }}
                >
                  Más recientes
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={page >= totalPages}
                  onClick={() => {
                    updateParams({ page: String(page + 1) })
                    ledgerRef.current?.scrollIntoView({ block: 'start' })
                  }}
                >
                  Más antiguos
                </Button>
              </div>
            </nav>
          )}
        </div>
      )}

      {canAccess && productId && (
        <AdjustStockDialog
          open={stockOpen || Boolean(writeOffLot)}
          onOpenChange={(open) => {
            setStockOpen(open)
            if (open) return
            setWriteOff((w) => w && { ...w, open: false })
            if (searchParams.has('baja')) updateParams({ baja: null })
          }}
          productId={productId}
          preferredLocationId={
            writeOffLot?.location_id ?? (locationFilter || undefined)
          }
          preferredBatchId={writeOffLot?.batch_id ?? undefined}
          preferredReason={writeOffLot ? 'expired' : undefined}
          preferredQuantity={writeOffLot?.quantity}
        />
      )}

      {canSeeCosts && productId && (
        <CostAdjustmentDialog
          // ?corregir=1 comes from the notice after stock came in without cost.
          open={adjustOpen || searchParams.get('corregir') === '1'}
          onOpenChange={(open) => {
            setAdjustOpen(open)
            if (!open) updateParams({ corregir: null })
          }}
          productId={productId}
          productName={data?.product_name ?? 'Este producto'}
          preferredLocationId={locationFilter || undefined}
        />
      )}

      {canSeeCosts && productId && (
        <PurchaseDetailSheet
          purchaseId={compraParam}
          movementId={selectedMovementId}
          currentProductId={productId}
          onClose={handleClosePurchase}
        />
      )}
    </div>
  )
}
