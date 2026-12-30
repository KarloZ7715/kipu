import { useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { WifiOffIcon, XIcon } from 'lucide-react'
import { type ReactNode, useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { CartCards } from '@/components/pos/cart-cards'
import { CartTable, type CartViewProps } from '@/components/pos/cart-table'
import {
  CheckoutDialog,
  type Confirmation,
} from '@/components/pos/checkout-dialog'
import { HeldSalesStrip } from '@/components/pos/held-sales-strip'
import { LastSale } from '@/components/pos/last-sale'
import { SearchBox } from '@/components/pos/search-box'
import { PayBar, SummaryPanel } from '@/components/pos/totals'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useMediaQuery } from '@/hooks/use-media-query'
import { useOnlineStatus } from '@/hooks/use-online-status'
import { usePosCart } from '@/hooks/use-pos-cart'
import { usePosCatalog } from '@/hooks/use-pos-catalog'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { useScanQueue } from '@/hooks/use-scan-queue'
import { dateInColombia, todayInColombia } from '@/lib/dates'
import { readDevicePref, writeDevicePref } from '@/lib/device-storage'
import {
  addItem,
  addItems,
  buildSale,
  parseSaleQuantity,
  patchLine,
  priceCart,
  removeLine,
  restoreLine,
  stepQuantity,
  switchPresentation,
} from '@/lib/pos-cart'
import {
  type PosCart,
  type PosCartLine,
  pushDeferred,
  readCart,
  takeDeferred,
} from '@/lib/pos-cart-store'
import {
  buildCatalogIndex,
  type CatalogItem,
  type CatalogSnapshot,
} from '@/lib/pos-catalog-db'
import {
  chargeCart,
  mapSaleError,
  totalChangedMessage,
} from '@/lib/pos-checkout'
import { baseQtyMilli } from '@/lib/pos-lots'
import { withinDiscountLimit } from '@/lib/pos-math'
import { buildResumeChanges, markPricesSeen } from '@/lib/pos-resume'
import { parseDecimalToMilli, parseRateToBps } from '@/lib/money'
import { printReceipt } from '@/lib/print-receipt'
import { parseQuantityInput } from '@/lib/stock'
import type { Sale } from '@/lib/receipt'
import type { Principal } from '@/providers/auth-provider'
import { lookupBarcode } from '@/providers/data-provider'
import { getCashierDiscountLimit } from '@/providers/discount-provider'
import { getPosAvailability, postSale } from '@/providers/pos-provider'

const OFFLINE = 'Sin conexión. Puedes armar la venta, pero no cobrarla.'

const timeOfDay = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'America/Bogota',
  hour: 'numeric',
  minute: '2-digit',
})
const dayAndTime = new Intl.DateTimeFormat('es-CO', {
  timeZone: 'America/Bogota',
  day: 'numeric',
  month: 'short',
  hour: 'numeric',
  minute: '2-digit',
})

function catalogAge(generatedAt: string): string {
  const at = new Date(generatedAt)
  if (dateInColombia(generatedAt) !== todayInColombia()) {
    return `Catálogo del ${dayAndTime.format(at)}`
  }
  const time = timeOfDay.format(at)
  return `Catálogo de ${time.startsWith('1:') ? 'la' : 'las'} ${time}`
}

type LineError = NonNullable<CartViewProps['lineError']> & {
  /** The catalog it was raised against; a newer one may have fixed it. */
  snapshot: CatalogSnapshot | null
}

const namesOf = (items: CatalogItem[]) =>
  items
    .map((i) => `${i.product_name} (${i.presentation_name})`)
    .join(', ')

export function PosWorkspace({
  user,
  register,
  sessionId,
  onChangeRegister,
}: {
  user: Principal
  register: string
  sessionId: string
  onChangeRegister: (() => void) | null
}) {
  const tenantId = user.tenant_id
  const isManager = user.role === 'owner' || user.role === 'admin'
  const navigate = useNavigate()
  const desktop = useMediaQuery('(min-width: 1024px)')
  const online = useOnlineStatus()
  const queryClient = useQueryClient()
  const refreshStock = useRefreshStock()
  const { mutate: checkError } = useOnError()
  const { showError, showSuccess } = useKipuToast()
  const catalog = usePosCatalog(tenantId)
  const paidElsewhere = useRef(() => {})
  const {
    state,
    waiting,
    update,
    reload,
    startNew,
    retry,
    hold,
    resume,
    rename,
    discard,
  } = usePosCart(tenantId, () => paidElsewhere.current())

  const searchRef = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [notice, setNotice] = useState<ReactNode>(null)
  const [selectedKey, setSelectedKey] = useState<string | null>(null)
  const [flashKey, setFlashKey] = useState<string | null>(null)
  const [editingKey, setEditingKey] = useState<string | null>(null)
  const [lineError, setLineError] = useState<LineError | null>(null)
  const [removed, setRemoved] = useState<{
    line: PosCartLine
    index: number
  } | null>(null)
  const [checkoutOpen, setCheckoutOpen] = useState(false)
  const [checkoutMessage, setCheckoutMessage] = useState<string | null>(null)
  const [pinError, setPinError] = useState<{ message: string } | null>(null)
  /** The server asked for a supervisor, whatever this screen computed. */
  const [approvalForced, setApprovalForced] = useState(false)
  const [sending, setSending] = useState(false)
  const [scanned, setScanned] = useState<CatalogItem[]>([])
  const [lastSale, setLastSale] = useState<Sale | null>(null)
  /** What changed in a resumed sale while it was on hold. */
  const [resumed, setResumed] = useState<{
    id: string
    changes: string[]
  } | null>(null)
  const switching = useRef(false)
  /** The sale on screen, for a check that outlives a render. */
  const activeId = useRef<string | null>(null)
  const [autoPrint, setAutoPrint] = useState(
    () => readDevicePref(tenantId, 'auto-print') === '1',
  )
  const checkoutRef = useRef(false)
  const sendingRef = useRef(false)
  const lastScanAt = useRef(0)
  /** What `scanned` holds, for callbacks that outlive a render. */
  const pending = useRef<CatalogItem[]>([])

  const cart = state.status === 'ready' ? state.cart : null
  const locked = Boolean(cart?.attempt)
  const priced =
    cart && catalog.snapshot
      ? priceCart(cart, catalog.index, catalog.snapshot.taxRegime)
      : null
  const totals = priced?.totals ?? null
  const cashier = user.role === 'cashier'
  const discountPolicy = useQuery({
    queryKey: ['discount-policy'],
    queryFn: getCashierDiscountLimit,
    enabled: cashier,
  })
  const limitPercent = discountPolicy.data ?? null
  const limitBps = limitPercent === null ? null : parseRateToBps(limitPercent)
  const needsPin =
    cashier &&
    limitBps !== null &&
    totals !== null &&
    priced !== null &&
    !withinDiscountLimit(priced.inputs, totals, limitBps)
  const canCharge = Boolean(priced?.chargeable) && online && !locked && !sending
  useEffect(() => {
    activeId.current = cart?.clientSaleId ?? null
  }, [cart?.clientSaleId])

  const setPending = (items: CatalogItem[]) => {
    pending.current = items
    setScanned(items)
  }
  const takePending = () => {
    const items = pending.current
    setPending([])
    return items
  }

  /**
   * Puts scans that are in no sale into the open one, or keeps them for the
   * next one if it cannot take them. Returns what to tell the cashier.
   */
  const absorb = (items: CatalogItem[]) => {
    if (items.length === 0) return null
    let left = items
    change((current) => {
      const result = addItems(current, items)
      left = result.left
      return result.cart
    })
    const added = items.filter((item) => !left.includes(item))
    pushDeferred(tenantId, left)
    return [
      added.length && `Se agregó a la venta: ${namesOf(added)}.`,
      left.length && `Para la próxima venta: ${namesOf(left)}.`,
    ]
      .filter(Boolean)
      .join(' ')
  }

  /** Closing never drops a scan. Returns the notice about them, if any. */
  const setCheckout = (open: boolean, waiting: CatalogItem[] = []) => {
    checkoutRef.current = open
    setCheckoutOpen(open)
    if (open) {
      setNotice(null)
      if (cashier) void discountPolicy.refetch()
      return null
    }
    setCheckoutMessage(null)
    setPinError(null)
    const message = absorb([...waiting, ...takePending()])
    if (message) setNotice(message)
    return message
  }

  const startNextSale = () => {
    const waiting = takeDeferred(tenantId)
    startNew((fresh) => addItems(fresh, waiting).cart)
  }

  const focusSearch = () => searchRef.current?.focus()
  const focusOn = (selector: string) =>
    requestAnimationFrame(() =>
      document.querySelector<HTMLElement>(selector)?.focus(),
    )
  const showLine = (key: string) => {
    setSelectedKey(key)
    requestAnimationFrame(() =>
      document
        .querySelector(`[data-row="${key}"]`)
        ?.scrollIntoView({ block: 'nearest' }),
    )
  }

  /** A change made by hand or by a scan makes old server errors stale. */
  const change = (apply: (cart: PosCart) => PosCart) => {
    setLineError(null)
    setApprovalForced(false)
    return update(apply)
  }

  const add = (item: CatalogItem) => {
    let added: ReturnType<typeof addItem> = null
    const changed = change((current) => {
      added = addItem(current, item)
      return added?.cart ?? current
    })
    const result = added as ReturnType<typeof addItem>
    if (!changed || !result) {
      setNotice(`No se agregó ${item.product_name} a la venta.`)
      return
    }
    setRemoved(null)
    showLine(result.key)
    setFlashKey(result.key)
    setTimeout(
      () => setFlashKey((key) => (key === result.key ? null : key)),
      600,
    )
    if (result.editQuantity) {
      // The weight is typed before charging, so checkout gives way.
      const fromCheckout = checkoutRef.current
      if (fromCheckout) setCheckout(false)
      if (!desktop) setEditingKey(result.key)
      else if (fromCheckout) {
        // After the closing dialog has returned focus.
        setTimeout(() => {
          document
            .querySelector<HTMLElement>(`[data-qty="${result.key}"]`)
            ?.focus()
        }, 100)
      } else focusOn(`[data-qty="${result.key}"]`)
    } else if (desktop && !checkoutRef.current) {
      const focused = document.activeElement
      // A second Enter from the scanner must not press a button, and the next
      // keys must not land in another line's quantity.
      if (
        !(focused instanceof HTMLInputElement) ||
        focused.hasAttribute('data-qty')
      ) {
        focusSearch()
      }
    }
  }

  const receive = (item: CatalogItem) => {
    const name = `${item.product_name} (${item.presentation_name})`
    if (!item.sellable) {
      setNotice(`${name} está inactivo y no se puede vender.`)
      return
    }
    if (!catalog.index.byPresentation.has(item.presentation_id)) {
      catalog.remember(item)
      void catalog.refresh()
    }
    if (sendingRef.current) {
      pushDeferred(tenantId, [item])
      setNotice(`${name} quedó para la próxima venta.`)
    } else if (checkoutRef.current) {
      setPending([...pending.current, item])
    } else if (locked) {
      setNotice(`No se agregó ${name}: hay un cobro sin confirmar.`)
    } else if (!cart) {
      setNotice(`No se agregó ${name}: no hay una venta abierta aquí.`)
    } else {
      add(item)
    }
  }

  const handleCode = async (code: string) => {
    lastScanAt.current = performance.now()
    let item = catalog.index.byBarcode.get(code) ?? null
    if (!item) {
      try {
        item = await lookupBarcode(code)
      } catch (err) {
        if ((err as { statusCode?: number }).statusCode === 401) checkError(err)
        setNotice(
          `No pudimos consultar el código ${code}. Revisa la conexión y vuelve a escanearlo.`,
        )
        return
      }
    }
    if (item) receive(item)
    else setNotice(`Código ${code} no encontrado.`)
    lastScanAt.current = performance.now()
  }

  useScanQueue({ enabled: true, onScan: handleCode })

  const openCheckout = () => {
    if (!online) showError(OFFLINE)
    else if (locked) showError('Primero comprueba el cobro pendiente.')
    else if (priced?.chargeable) setCheckout(true)
    else if (priced?.saleDiscountError) {
      showError('Revisa el descuento de la venta antes de cobrar.')
    } else if (cart?.lines.length) {
      showError('Revisa las líneas antes de cobrar.')
    }
  }

  const remove = (key: string) => {
    const index = cart?.lines.findIndex((l) => l.key === key) ?? -1
    if (!cart || index < 0) return
    const line = cart.lines[index]
    if (!change((current) => removeLine(current, key))) return
    setRemoved({ line, index })
    const next = cart.lines[index + 1] ?? cart.lines[index - 1]
    setSelectedKey(next?.key ?? null)
    focusSearch()
  }

  /** Drops what belonged to the sale that just left the screen. */
  const clearSaleState = () => {
    setNotice(null)
    setRemoved(null)
    setLineError(null)
    setSelectedKey(null)
    setEditingKey(null)
    setResumed(null)
    setApprovalForced(false)
  }

  const holdSale = () => {
    if (sendingRef.current || switching.current || !cart?.lines.length) return
    if (locked) showError('Primero comprueba el cobro pendiente.')
    else {
      if (catalog.snapshot) {
        update((current) => markPricesSeen(current, catalog.index))
      }
      if (hold()) {
        sessionStorage.removeItem(`kipu:pos:resumed:${tenantId}`)
        clearSaleState()
        focusSearch()
      } else setNotice('Este equipo no pudo guardar la venta en espera.')
    }
  }

  const checkResumed = async (id: string) => {
    const stored = readCart(tenantId, id)
    if (!stored || stored.attempt) return
    const productIds = [...new Set(stored.lines.map((l) => l.productId))]
    const [snapshot, availability] = await Promise.all([
      catalog.refresh(),
      // Offline, or without an answer, only the catalog is compared.
      productIds.length
        ? getPosAvailability(sessionId, productIds).catch((err) => {
            if ((err as { statusCode?: number }).statusCode === 401) {
              checkError(err)
            }
            return []
          })
        : [],
    ])
    // Another sale is on screen now; this one is checked when it comes back.
    if (!snapshot || activeId.current !== id) return
    const index = buildCatalogIndex(snapshot.items)
    const current = readCart(tenantId, id)
    if (!current) return
    const changes = buildResumeChanges(current, index, availability)
    if (changes.length) {
      try {
        sessionStorage.setItem(`kipu:pos:resumed:${tenantId}`, id)
      } catch {
        // Ignore storage errors in private mode.
      }
      setResumed({ id, changes })
    } else {
      try {
        sessionStorage.removeItem(`kipu:pos:resumed:${tenantId}`)
      } catch {
        // Ignore storage errors.
      }
    }
  }

  const checkResumedRef = useRef(checkResumed)
  useEffect(() => {
    checkResumedRef.current = checkResumed
  })
  const activeCartId = cart?.clientSaleId ?? null
  useEffect(() => {
    if (!activeCartId) return
    try {
      if (sessionStorage.getItem(`kipu:pos:resumed:${tenantId}`) === activeCartId) {
        void checkResumedRef.current(activeCartId)
      }
    } catch {
      // Ignore storage errors.
    }
  }, [tenantId, activeCartId])

  const resumeSale = async (id: string) => {
    if (sendingRef.current || switching.current) return
    if (cart?.lines.length && catalog.snapshot) {
      update((current) => markPricesSeen(current, catalog.index))
    }
    switching.current = true
    const result = await resume(id)
    switching.current = false
    if (result === 'resumed') {
      clearSaleState()
      activeId.current = id
      focusSearch()
      void checkResumed(id)
    } else if (result === 'elsewhere') setNotice('Abierta en otra pestaña')
    else if (result === 'gone') setNotice('Esa venta ya no está en espera.')
    else if (result === 'blocked') {
      showError('Primero comprueba el cobro pendiente.')
    } else setNotice('Este equipo no pudo guardar la venta en espera.')
  }

  const discardSale = async (id: string) => {
    const result = await discard(id)
    if (result === 'gone') setNotice('Esa venta ya no está en espera.')
    else if (result === 'elsewhere') setNotice('Abierta en otra pestaña')
    else if (result === 'blocked') {
      showError('Primero comprueba el cobro pendiente.')
    }
    focusSearch()
  }

  useEffect(() => {
    if (!removed) return
    const timer = setTimeout(() => setRemoved(null), 8000)
    return () => clearTimeout(timer)
  }, [removed])

  useEffect(() => {
    paidElsewhere.current = () => {
      // This tab is already on a new cart.
      setCheckout(false, takeDeferred(tenantId))
      showSuccess('Esa venta ya se cobró en otra pestaña.')
    }
  })

  const unchargeable =
    checkoutOpen && !sending && priced !== null && !priced.chargeable
  const closeUnchargeable = () => {
    const added = setCheckout(false)
    setNotice(
      [
        'La venta cambió y ya no se puede cobrar así. Revisa las líneas.',
        added,
      ]
        .filter(Boolean)
        .join(' '),
    )
  }
  const closeUnchargeableRef = useRef(closeUnchargeable)
  useEffect(() => {
    closeUnchargeableRef.current = closeUnchargeable
  })
  useEffect(() => {
    if (unchargeable) closeUnchargeableRef.current()
  }, [unchargeable])

  const finish = (sale: Sale) => {
    setLastSale(sale)
    setCheckout(false)
    setRemoved(null)
    setLineError(null)
    setSelectedKey(null)
    setApprovalForced(false)
    startNextSale()
    refreshStock()
    for (const key of [
      'sales',
      'cash-registers',
      'cash-sessions',
      'cash-session',
    ]) {
      void queryClient.invalidateQueries({ queryKey: [key] })
    }
    void catalog.refresh()
    focusOn('[role="combobox"]')
    if (autoPrint) {
      printReceipt({ sale, copy: false }).catch(() =>
        showError('No pudimos abrir la impresión. Usa Reimprimir tiquete.'),
      )
    }
  }

  /** Sends the sale, or resends the saved one when there is no confirmation. */
  const charge = async (confirmation: Confirmation | null) => {
    if (!cart || sendingRef.current) return
    const payload =
      !confirmation || !totals
        ? null
        : buildSale(
            cart,
            sessionId,
            totals.totalCents,
            confirmation.payments,
            confirmation.buyer,
          )
    const lines = cart.lines.map((l) => {
      const item = catalog.index.byPresentation.get(l.presentationId)
      return {
        productId: l.productId,
        baseUnit: item?.base_unit ?? l.baseUnit,
        factorMilli: item && parseDecimalToMilli(item.conversion_factor),
        baseMilli:
          item &&
          baseQtyMilli(
            parseSaleQuantity(l.quantityRaw),
            item.conversion_factor,
          ),
        pickedMilli: l.picks?.map(
          (p) => parseQuantityInput(p.quantityRaw) ?? 0n,
        ),
      }
    })
    const keys = cart.lines.map((l) => l.key)
    sendingRef.current = true
    setSending(true)
    setCheckoutMessage(null)
    setPinError(null)
    setNotice(null)
    const result = await chargeCart(
      tenantId,
      cart.clientSaleId,
      payload,
      postSale,
      confirmation?.approval,
    )
    sendingRef.current = false
    setSending(false)

    if (result.status === 'paid') {
      finish(result.sale)
      return
    }
    if (result.status === 'gone') {
      setCheckout(false)
      startNextSale()
      return
    }
    reload()
    if (result.status === 'not_saved') {
      setCheckout(false)
      setNotice(
        'Este equipo no pudo guardar el cobro, así que no se envió. Libera espacio e intenta de nuevo.',
      )
      return
    }
    if ((result.error as { statusCode?: number }).statusCode === 401) {
      checkError(result.error)
    }
    if (result.status === 'unconfirmed') {
      setCheckout(false)
      return
    }
    const failure = mapSaleError(result.error, { isManager, lines })
    switch (failure.kind) {
      case 'pin':
        setApprovalForced(true)
        if (checkoutRef.current) setPinError({ message: failure.message })
        else setNotice(failure.message)
        return
      case 'approval_required': {
        setApprovalForced(true)
        void discountPolicy.refetch()
        if (checkoutRef.current) {
          setCheckoutMessage('Falta el PIN de un supervisor.')
        } else {
          setNotice(
            'No quedó cobrada: falta el PIN de un supervisor. Vuelve a Cobrar.',
          )
        }
        return
      }
      case 'buyer':
        if (checkoutRef.current) setCheckoutMessage(failure.message)
        else setNotice(failure.message)
        return
      case 'total_changed': {
        const message = totalChangedMessage(
          BigInt(result.payload.total_cents ?? 0),
          failure.totalCents,
        )
        // Stays sending until the new prices are in.
        setSending(true)
        await catalog.refresh()
        setSending(false)
        if (checkoutRef.current) setCheckoutMessage(message)
        else setNotice(message)
        return
      }
      case 'already_paid':
        setCheckout(false)
        startNextSale()
        setNotice(
          <>
            Esta venta ya se había cobrado.{' '}
            <Link
              to={`/caja/ventas?venta=${failure.saleId}`}
              className="font-bold underline"
            >
              Ver la venta N.º {failure.saleNumber}
            </Link>
          </>,
        )
        return
      case 'session_closed':
        setCheckout(false)
        showError('El turno se cerró. La venta quedó guardada en este equipo.')
        void queryClient.invalidateQueries({ queryKey: ['cash-registers'] })
        return
      case 'line': {
        setCheckout(false)
        const key = keys[failure.index]
        if (key) {
          setLineError({ key, ...failure, snapshot: catalog.snapshot })
          showLine(key)
          if (desktop) focusOn(`[data-row="${key}"]`)
        } else setNotice(failure.message)
        // The refresh this rejection asks for must not clear it.
        void catalog.refresh().then((snapshot) =>
          setLineError((current) => current && { ...current, snapshot }),
        )
        return
      }
      default:
        setCheckout(false)
        setNotice(failure.message)
    }
  }

  const handleKey = (event: KeyboardEvent) => {
    if (event.defaultPrevented || event.ctrlKey || event.metaKey) return
    // Not by role: toasts are dialogs too.
    const layer =
      '[data-slot$="dialog-content"], [data-slot="sheet-content"], [data-slot="popover-content"]'
    if (event.altKey || document.querySelector(`${layer}, .note`)) return
    const target = event.target as HTMLElement
    if (event.key === 'F2') {
      event.preventDefault()
      focusSearch()
      searchRef.current?.select()
      return
    }
    if (event.key === 'F8') {
      event.preventDefault()
      if (!event.repeat) holdSale()
      return
    }
    if (event.key === 'F4') {
      event.preventDefault()
      openCheckout()
      return
    }
    const inSearch = target === searchRef.current
    if (event.key === 'Escape') {
      if (inSearch && query) setQuery('')
      else if (inSearch) setNotice(null)
      focusSearch()
      return
    }
    const onRow = Boolean(target.dataset.row)
    const free = onRow || target === document.body || (inSearch && !query)
    if (!free || !cart?.lines.length) return
    const at = cart.lines.findIndex((l) => l.key === selectedKey)
    const selected = cart.lines[at]
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      const step = event.key === 'ArrowDown' ? 1 : -1
      const next =
        cart.lines[
          at < 0
            ? 0
            : Math.min(cart.lines.length - 1, Math.max(0, at + step))
        ]
      setSelectedKey(next.key)
      focusOn(`[data-row="${next.key}"]`)
      return
    }
    if (!selected) return
    if (event.key === '+' || event.key === '-') {
      event.preventDefault()
      const step = event.key === '+' ? 1 : -1
      change((current) => stepQuantity(current, selected.key, step))
    } else if (event.key === 'Delete') {
      event.preventDefault()
      remove(selected.key)
    } else if (event.key === 'Enter' && onRow) {
      event.preventDefault()
      focusOn(`[data-qty="${selected.key}"]`)
    }
  }

  const handleKeyRef = useRef(handleKey)
  useEffect(() => {
    handleKeyRef.current = handleKey
  })
  useEffect(() => {
    const listener = (event: KeyboardEvent) => handleKeyRef.current(event)
    window.addEventListener('keydown', listener)
    return () => window.removeEventListener('keydown', listener)
  }, [])

  /** The cart stays on this device while the stock is written off. */
  const writeOff = (productId: string) =>
    void navigate(`/catalogo/productos/${productId}/kardex?baja=1`)
  const setPicks = (key: string, picks: PosCartLine['picks']) =>
    change((c) => patchLine(c, key, { picks }))

  const view: CartViewProps = {
    lines: priced?.lines ?? [],
    siblingsOf: (productId) => catalog.index.byProduct.get(productId) ?? [],
    disabled: locked || sending,
    selectedKey,
    flashKey,
    // A newer catalog makes the server's answer stale.
    lineError: lineError?.snapshot === catalog.snapshot ? lineError : null,
    cashier,
    sessionId,
    isManager,
    onPicks: setPicks,
    onWriteOff: writeOff,
    onLineAction: (key, action) => {
      switch (action.type) {
        case 'write_off':
          writeOff(action.productId)
          break
        case 'remove':
          remove(key)
          break
        case 'keep':
          change((c) =>
            patchLine(c, key, { quantityRaw: action.quantityRaw }),
          )
          break
        case 'auto_lot':
          setPicks(key, null)
      }
    },
    onDiscount: (key, discount) =>
      change((c) => patchLine(c, key, { discount })),
    onSelect: setSelectedKey,
    onQuantity: (key, raw) =>
      change((c) => patchLine(c, key, { quantityRaw: raw })),
    onStep: (key, step) => change((c) => stepQuantity(c, key, step)),
    onPresentation: (key, item) =>
      change((c) => switchPresentation(c, key, item)),
    onRemove: remove,
    onDone: focusSearch,
  }

  const saleOffCents =
    priced && totals ? priced.beforeSaleDiscountCents - totals.totalCents : 0n
  const storedSaleDiscountCents =
    totals?.lines.reduce((sum, l) => sum + l.saleDiscountCents, 0n) ?? 0n
  const saleDiscount = {
    saleId: cart?.clientSaleId ?? '',
    discount: cart?.saleDiscount ?? null,
    offCents: saleOffCents,
    includesTax: Boolean(
      totals && saleOffCents > 0n && saleOffCents !== storedSaleDiscountCents,
    ),
    error: priced?.saleDiscountError ?? null,
    disabled: locked || sending || !cart?.lines.length,
    onChange: (next: PosCart['saleDiscount']) =>
      change((c) => ({ ...c, saleDiscount: next })),
  }

  const status = !online
    ? OFFLINE
    : catalog.snapshot
      ? catalogAge(catalog.snapshot.generatedAt)
      : catalog.failed
        ? 'No pudimos cargar el catálogo'
        : 'Cargando catálogo…'

  const statusBar = (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p
        role="status"
        className="inline-flex items-center gap-1.5 text-xs text-muted-foreground"
      >
        {!online && <WifiOffIcon className="size-3.5" aria-hidden="true" />}
        {status}
      </p>
      {!catalog.snapshot && catalog.failed && (
        <Button
          variant="outline"
          className="h-9"
          onClick={() => void catalog.refresh()}
        >
          Reintentar
        </Button>
      )}
      {!desktop && (
        <p className="text-xs">
          <strong>{register}</strong> · {user.full_name}
        </p>
      )}
      {onChangeRegister && (
        <Button variant="outline" className="h-9" onClick={onChangeRegister}>
          Cambiar caja
        </Button>
      )}
    </div>
  )

  const shortcuts = (
    <p className="text-[11px] text-muted-foreground">
      F2 buscar · ↑↓ elegir línea · + − cantidad · Enter editar · Supr quitar ·
      F4 cobrar · F8 en espera · Esc volver
    </p>
  )

  const banners = (
    <>
      {locked && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive bg-destructive-tint p-3"
        >
          <p className="font-bold">
            No sabemos si quedó cobrada. No vuelvas a cobrarle.
          </p>
          <Button
            className="h-11"
            disabled={sending || !online}
            onClick={() => void charge(null)}
          >
            {sending ? 'Comprobando…' : 'Comprobar'}
          </Button>
        </div>
      )}
      {resumed && resumed.id === cart?.clientSaleId && (
        <div
          role="alert"
          className="flex items-center justify-between gap-2 rounded-lg border border-maiz bg-paper-note py-1 pr-1 pl-3 text-sm font-semibold text-maiz-ink"
        >
          <p className="min-w-0 break-words">
            Cambió desde que la pausaste: {resumed.changes.join(' ')}
          </p>
          <Button
            variant="outline"
            className="h-9 shrink-0 text-foreground"
            onClick={() => {
              if (catalog.snapshot) {
                update((current) => markPricesSeen(current, catalog.index))
              }
              try {
                sessionStorage.removeItem(`kipu:pos:resumed:${tenantId}`)
              } catch {
                // Ignore storage errors.
              }
              setResumed(null)
              focusSearch()
            }}
          >
            Entendido
          </Button>
        </div>
      )}
      {notice && (
        <div
          role="alert"
          className="flex items-center justify-between gap-2 rounded-lg border border-maiz bg-paper-note py-1 pr-1 pl-3 text-sm font-semibold"
        >
          <p className="min-w-0 break-words">{notice}</p>
          <Button
            variant="ghost"
            size="icon-lg"
            aria-label="Cerrar aviso"
            onClick={() => {
              setNotice(null)
              focusSearch()
            }}
          >
            <XIcon />
          </Button>
        </div>
      )}
      {removed && (
        <div
          role="status"
          className="flex items-center justify-between gap-2 rounded-lg bg-muted py-1 pr-1 pl-3 text-sm"
        >
          Línea quitada.
          <Button
            variant="outline"
            className="h-9"
            onClick={() => {
              change((c) => restoreLine(c, removed.line, removed.index))
              setSelectedKey(removed.line.key)
              setRemoved(null)
              focusSearch()
            }}
          >
            Deshacer
          </Button>
        </div>
      )}
    </>
  )

  const strip = (
    <HeldSalesStrip
      active={cart}
      waiting={waiting}
      busy={sending}
      desktop={desktop}
      returnFocus={searchRef}
      onHold={holdSale}
      onResume={(id) => void resumeSale(id)}
      onRename={rename}
      onDiscard={(id) => void discardSale(id)}
    />
  )

  if (state.status === 'elsewhere') {
    return (
      <>
      <div className="px-3">{strip}</div>
      <div className="kx-blank mx-auto mt-6 max-w-md gap-2 rounded-xl border border-border bg-card">
        {banners}
        <h2 className="text-lg font-extrabold">Abierta en otra pestaña</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          Sigue esta venta allí, o empieza otra aquí.
        </p>
        <div className="mt-4 flex flex-wrap justify-center gap-2">
          <Button variant="outline" className="h-11" onClick={retry}>
            Volver a intentar
          </Button>
          <Button className="h-11" onClick={() => startNew()}>
            Empezar otra venta
          </Button>
        </div>
      </div>
      </>
    )
  }

  const hasLines = Boolean(cart?.lines.length)
  const lastSaleView = lastSale && (
    <LastSale
      sale={lastSale}
      compact={hasLines}
      autoPrint={autoPrint}
      onAutoPrint={(value) => {
        setAutoPrint(value)
        writeDevicePref(tenantId, 'auto-print', value ? '1' : '0')
      }}
    />
  )
  const contents =
    !cart || (hasLines && !catalog.snapshot) ? (
      <Skeleton className="m-3 h-40" aria-busy="true" />
    ) : hasLines ? (
      desktop ? (
        <CartTable {...view} />
      ) : (
        <CartCards
          {...view}
          editingKey={editingKey}
          onEdit={setEditingKey}
          returnFocus={searchRef}
        />
      )
    ) : (
      <div className="flex flex-col items-center gap-4 p-6">
        <p className="text-center text-sm text-muted-foreground">
          Escanea un producto o búscalo para empezar la venta.
        </p>
        {lastSaleView}
      </div>
    )

  const search = (
    <SearchBox
      ref={searchRef}
      query={query}
      onQueryChange={setQuery}
      index={catalog.index}
      onPick={receive}
      onCode={(code) => void handleCode(code)}
      onNoMatch={(value) => setNotice(`Sin resultados para «${value}».`)}
      desktop={desktop}
    />
  )

  return (
    <>
      <h1 className="sr-only">Vender</h1>
      {desktop ? (
        <div className="flex h-[calc(100dvh-3.5rem)] flex-col">
          <div className="px-3 pt-1">{strip}</div>
          <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_360px] gap-3 p-3">
          <section className="flex min-h-0 flex-col gap-2 rounded-xl border border-border bg-card p-3">
            {search}
            {banners}
            <div className="min-h-0 flex-1 overflow-y-auto">{contents}</div>
          </section>
          <SummaryPanel
            totals={totals}
            saleDiscount={saleDiscount}
            needsPin={needsPin}
            register={register}
            cashier={user.full_name}
            canCharge={canCharge}
            onCharge={openCheckout}
            header={statusBar}
            footer={
              <>
                {hasLines && lastSaleView}
                {shortcuts}
              </>
            }
          />
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-2 px-3 pt-1 pb-20">
          {strip}
          {statusBar}
          {search}
          {banners}
          {hasLines && lastSaleView}
          {contents}
          <PayBar
            totals={totals}
            saleDiscount={saleDiscount}
            needsPin={needsPin}
            canCharge={canCharge}
            onCharge={openCheckout}
            returnFocus={searchRef}
          />
        </div>
      )}
      {checkoutOpen && totals && (
        <CheckoutDialog
          totalCents={totals.totalCents}
          canCharge={Boolean(priced?.chargeable) && online}
          sending={sending}
          message={checkoutMessage}
          notice={notice}
          scanned={scanned}
          lastScanAt={lastScanAt}
          returnFocus={searchRef}
          role={user.role}
          needsApproval={cashier && (needsPin || approvalForced)}
          limitPercent={limitPercent}
          pinError={pinError}
          onAddScanned={() => {
            // Taken first: a weighed item closes the checkout midway.
            for (const item of takePending()) add(item)
          }}
          onLeaveScanned={() => pushDeferred(tenantId, takePending())}
          onConfirm={(confirmation) => void charge(confirmation)}
          onClose={() => setCheckout(false)}
        />
      )}
    </>
  )
}
