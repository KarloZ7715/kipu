// The point of sale's carts on this device. Each cart has its own localStorage
// key and keeps one client_sale_id for life, so a sale can be retried but never
// charged twice. A "paid" marker stops any tab from bringing a paid cart back.
import type { components } from '@/api/schema'
import type { BaseUnit } from '@/lib/money'
import type { CatalogItem } from '@/lib/pos-catalog-db'

/** The exact body of POST /sales. A supervisor PIN is never stored. */
export type SalePayload = Omit<
  components['schemas']['CreateSaleInputBody'],
  '$schema' | 'approval'
>

export type PosDiscount = { kind: 'percent' | 'fixed'; raw: string }

export type PosCartLine = {
  key: string
  presentationId: string
  productId: string
  quantityRaw: string
  discount: PosDiscount | null
  /** Lots chosen by hand, in base units; null leaves the choice to the server. */
  picks: Array<{
    batchId: string
    quantityRaw: string
    lotCode?: string
  }> | null
  /** Only to tell that the price changed. Never used to compute a total. */
  seenPriceCents: number
  /** Only to name the line once the catalog drops it. */
  productName?: string
  presentationName?: string
  baseUnit?: BaseUnit
}

export type PosCart = {
  clientSaleId: string
  label: string | null
  heldAt: string | null
  lines: PosCartLine[]
  saleDiscount: PosDiscount | null
  /** Set while the outcome of a charge is unknown; the cart is locked then. */
  attempt: SalePayload | null
}

const CART = 'kipu:pos:cart:'
const PAID = 'kipu:pos:paid:'
const ACTIVE = 'kipu:pos:active:'
const DEFERRED = 'kipu:pos:deferred:'
const CHANNEL = 'kipu-pos-sync'
const PAID_TTL_MS = 24 * 60 * 60 * 1000
const TAB_ID = `${Date.now()}-${Math.random().toString(36).slice(2)}`

const cartKey = (tenantId: string, id: string) => `${CART}${tenantId}:${id}`
const paidKey = (tenantId: string, id: string) => `${PAID}${tenantId}:${id}`

/** Keys are own properties, as in the browser's storage. */
function memoryStorage(): Storage {
  return Object.create({
    getItem(this: Record<string, string>, key: string) {
      return this[key] ?? null
    },
    setItem(this: Record<string, string>, key: string, value: string) {
      this[key] = value
    },
    removeItem(this: Record<string, string>, key: string) {
      delete this[key]
    },
  }) as Storage
}

const fallbacks = { local: memoryStorage(), session: memoryStorage() }

function storage(kind: 'local' | 'session'): Storage {
  try {
    const found = kind === 'local' ? localStorage : sessionStorage
    found.getItem(CART)
    return found
  } catch {
    return fallbacks[kind]
  }
}

export function randomUuid(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  // randomUUID needs a secure context; a shop may serve plain HTTP on its LAN.
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

export function newCart(): PosCart {
  return {
    clientSaleId: randomUuid(),
    label: null,
    heldAt: null,
    lines: [],
    saleDiscount: null,
    attempt: null,
  }
}

export function isPaid(tenantId: string, id: string): boolean {
  return storage('local').getItem(paidKey(tenantId, id)) !== null
}

export function readCart(tenantId: string, id: string): PosCart | null {
  if (isPaid(tenantId, id)) return null
  try {
    const cart = JSON.parse(
      storage('local').getItem(cartKey(tenantId, id)) ?? 'null',
    ) as PosCart | null
    return cart?.clientSaleId === id && Array.isArray(cart.lines) ? cart : null
  } catch {
    return null
  }
}

function write(tenantId: string, cart: PosCart): boolean {
  try {
    storage('local').setItem(
      cartKey(tenantId, cart.clientSaleId),
      JSON.stringify(cart),
    )
    return true
  } catch {
    return false
  }
}

/** Stores a cart that was just created. */
export function addCart(tenantId: string, cart: PosCart): boolean {
  return !isPaid(tenantId, cart.clientSaleId) && write(tenantId, cart)
}

/**
 * Updates a stored cart. It never creates one, so a cart that was paid or wiped
 * in another tab stays gone.
 */
export function saveCart(tenantId: string, cart: PosCart): boolean {
  return readCart(tenantId, cart.clientSaleId) !== null && write(tenantId, cart)
}

export function removeCart(tenantId: string, id: string): void {
  storage('local').removeItem(cartKey(tenantId, id))
}

export function listCarts(tenantId: string): PosCart[] {
  const prefix = cartKey(tenantId, '')
  return Object.keys(storage('local'))
    .filter((key) => key.startsWith(prefix))
    .map((key) => readCart(tenantId, key.slice(prefix.length)))
    .filter((cart) => cart !== null)
}

/** Whether signing out would lose a sale in the making. */
export function hasPendingCarts(tenantId: string): boolean {
  return listCarts(tenantId).some(
    (cart) => cart.lines.length > 0 || cart.attempt !== null,
  )
}

export const MAX_LABEL_LENGTH = 40
const HELD_LABEL = 'En espera '
const HELD_LABEL_PATTERN = /^En espera (\d+)$/

const isPending = (cart: PosCart) =>
  cart.lines.length > 0 || cart.attempt !== null

/** The lowest "En espera N" no stored cart is using. */
function nextHeldLabel(tenantId: string): string {
  const used = new Set(
    listCarts(tenantId).map((cart) =>
      Number(HELD_LABEL_PATTERN.exec(cart.label ?? '')?.[1]),
    ),
  )
  let n = 1
  while (used.has(n)) n++
  return `${HELD_LABEL}${n}`
}

/** Tells other tabs to reread their held sales. */
export function notifyHeld(tenantId: string): void {
  try {
    const channel = new BroadcastChannel(CHANNEL)
    channel.postMessage({ type: 'held-changed', tenantId, source: TAB_ID })
    channel.close()
  } catch {
    // The storage event still reaches the other tabs.
  }
}

/**
 * Sets a cart aside. Not an empty one, nor one with a charge in doubt. False
 * when nothing was stored, so the caller must keep showing it.
 */
export function holdCart(
  tenantId: string,
  id: string,
  now = new Date(),
): boolean {
  const cart = readCart(tenantId, id)
  if (!cart || cart.attempt || cart.lines.length === 0) return false
  const saved = saveCart(tenantId, {
    ...cart,
    label: cart.label ?? nextHeldLabel(tenantId),
    heldAt: now.toISOString(),
  })
  if (saved) notifyHeld(tenantId)
  return saved
}

/** Takes a cart off hold, keeping its label and client_sale_id. */
export function unholdCart(tenantId: string, id: string): PosCart | null {
  const cart = readCart(tenantId, id)
  if (!cart) return null
  const active = { ...cart, heldAt: null }
  saveCart(tenantId, active)
  notifyHeld(tenantId)
  return active
}

export type SwitchResult =
  | { status: 'switched'; cart: PosCart }
  | { status: 'gone' }
  /** The cart on screen has a charge in doubt, so it cannot be set aside. */
  | { status: 'blocked' }
  | { status: 'not_saved' }

/**
 * Puts the held cart `targetId` in place of `currentId`, which is held first if
 * it has lines and dropped if it is empty. The caller holds the target's lock.
 */
export function switchCart(
  tenantId: string,
  currentId: string | null,
  targetId: string,
): SwitchResult {
  if (!readCart(tenantId, targetId)) return { status: 'gone' }
  const current = currentId ? readCart(tenantId, currentId) : null
  if (current && current.clientSaleId !== targetId) {
    if (current.attempt) return { status: 'blocked' }
    if (current.lines.length === 0) {
      removeCart(tenantId, current.clientSaleId)
    } else if (!holdCart(tenantId, current.clientSaleId)) {
      return { status: 'not_saved' }
    }
  }
  const cart = unholdCart(tenantId, targetId)
  return cart ? { status: 'switched', cart } : { status: 'gone' }
}

/** An empty name gives a held cart its number back, and leaves others unnamed. */
export function renameCart(
  tenantId: string,
  id: string,
  label: string,
): boolean {
  const cart = readCart(tenantId, id)
  if (!cart) return false
  const name = label.trim().slice(0, MAX_LABEL_LENGTH).trim()
  const saved = saveCart(tenantId, {
    ...cart,
    label: name || (cart.heldAt ? nextHeldLabel(tenantId) : null),
  })
  if (saved) notifyHeld(tenantId)
  return saved
}

/** A cart with a charge in doubt is never discarded. */
export function discardCart(tenantId: string, id: string): boolean {
  const cart = readCart(tenantId, id)
  if (!cart || cart.attempt) return false
  removeCart(tenantId, id)
  notifyHeld(tenantId)
  return true
}

/**
 * The sales waiting beside the one on screen: every held cart, and any pending
 * one that no tab owns, such as after a crash. Oldest first.
 */
export function listWaitingCarts(
  tenantId: string,
  activeId: string | null,
  owned: ReadonlySet<string> = new Set(),
): PosCart[] {
  return listCarts(tenantId)
    .filter(
      (cart) =>
        cart.clientSaleId !== activeId &&
        isPending(cart) &&
        (cart.heldAt !== null || !owned.has(cart.clientSaleId)),
    )
    .sort(
      (a, b) =>
        (a.heldAt ?? '').localeCompare(b.heldAt ?? '') ||
        a.clientSaleId.localeCompare(b.clientSaleId),
    )
}

/**
 * Sales set aside, unconfirmed, or left in another tab on this device, for the
 * shift-close warning. The un-held sale currently open in this tab is excluded.
 */
export function countHeldSales(tenantId: string): number {
  const active = readActiveCartId(tenantId)
  return listCarts(tenantId).filter(
    (cart) =>
      isPending(cart) &&
      (cart.heldAt !== null ||
        cart.attempt !== null ||
        cart.clientSaleId !== active),
  ).length
}

/** Calls `onChange` when another tab may have changed the waiting sales. */
export function subscribeHeld(
  tenantId: string,
  onChange: () => void,
): () => void {
  let channel: BroadcastChannel | null = null
  try {
    channel = new BroadcastChannel(CHANNEL)
    channel.onmessage = ({ data }) => {
      if (data?.source !== TAB_ID && data?.tenantId === tenantId) onChange()
    }
  } catch {
    // Older browsers rely on the storage event.
  }
  const prefixes = [cartKey(tenantId, ''), paidKey(tenantId, '')]
  const onStorage = (event: StorageEvent) => {
    if (prefixes.some((prefix) => event.key?.startsWith(prefix))) onChange()
  }
  // A tab that closes or crashes frees its cart without telling anyone.
  window.addEventListener('focus', onChange)
  window.addEventListener('storage', onStorage)
  return () => {
    channel?.close()
    window.removeEventListener('focus', onChange)
    window.removeEventListener('storage', onStorage)
  }
}

export function markPaid(
  tenantId: string,
  id: string,
  saleNumber: number | null,
  now = Date.now(),
): void {
  const marker = JSON.stringify({ at: now, saleNumber })
  try {
    // Writing it also raises the storage event that other tabs listen to.
    storage('local').setItem(paidKey(tenantId, id), marker)
  } catch {
    fallbacks.local.setItem(paidKey(tenantId, id), marker)
  }
  removeCart(tenantId, id)
  try {
    const channel = new BroadcastChannel(CHANNEL)
    channel.postMessage({ type: 'paid', tenantId, id, source: TAB_ID })
    channel.close()
  } catch {
    // The storage event still reaches the other tabs.
  }
}

export function prunePaid(tenantId: string, now = Date.now()): void {
  const local = storage('local')
  const prefix = paidKey(tenantId, '')
  for (const key of Object.keys(local)) {
    if (!key.startsWith(prefix)) continue
    let at = 0
    try {
      at = (JSON.parse(local.getItem(key) ?? '{}') as { at?: number }).at ?? 0
    } catch {
      // Unreadable: drop it.
    }
    if (now - at > PAID_TTL_MS) local.removeItem(key)
  }
}

/** Calls `onPaid` when another tab charges a cart. */
export function subscribePaid(
  tenantId: string,
  onPaid: (id: string) => void,
): () => void {
  let channel: BroadcastChannel | null = null
  try {
    channel = new BroadcastChannel(CHANNEL)
    channel.onmessage = ({ data }) => {
      // A channel also hears the other channels of its own tab.
      if (data?.type !== 'paid' || data.source === TAB_ID) return
      if (data.tenantId === tenantId) onPaid(data.id)
    }
  } catch {
    // Older browsers rely on the storage event.
  }
  const prefix = paidKey(tenantId, '')
  const onStorage = (event: StorageEvent) => {
    if (event.key?.startsWith(prefix) && event.newValue) {
      onPaid(event.key.slice(prefix.length))
    }
  }
  window.addEventListener('storage', onStorage)
  return () => {
    channel?.close()
    window.removeEventListener('storage', onStorage)
  }
}

export function readActiveCartId(tenantId: string): string | null {
  return storage('session').getItem(`${ACTIVE}${tenantId}`)
}

export function writeActiveCartId(tenantId: string, id: string): void {
  try {
    storage('session').setItem(`${ACTIVE}${tenantId}`, id)
  } catch {
    // A reload then picks up whichever cart has lines.
  }
}

/** Holds the scans that sessionStorage refused to store. */
const unsavedDeferred = new Map<string, CatalogItem[]>()

function readDeferred(tenantId: string): CatalogItem[] {
  const unsaved = unsavedDeferred.get(tenantId)
  if (unsaved) return unsaved
  try {
    const items: unknown = JSON.parse(
      storage('session').getItem(`${DEFERRED}${tenantId}`) ?? '[]',
    )
    return Array.isArray(items) ? (items as CatalogItem[]) : []
  } catch {
    return []
  }
}

/** Keeps scans for the next sale, across a reload of this tab. */
export function pushDeferred(tenantId: string, items: CatalogItem[]): void {
  if (items.length === 0) return
  const all = [...readDeferred(tenantId), ...items]
  try {
    storage('session').setItem(`${DEFERRED}${tenantId}`, JSON.stringify(all))
    unsavedDeferred.delete(tenantId)
  } catch {
    unsavedDeferred.set(tenantId, all)
  }
}

/** The scans kept for the next sale, which are then forgotten. */
export function takeDeferred(tenantId: string): CatalogItem[] {
  const items = readDeferred(tenantId)
  unsavedDeferred.delete(tenantId)
  storage('session').removeItem(`${DEFERRED}${tenantId}`)
  return items
}

/** Removes every business's carts and markers, when someone signs out. */
export function wipeCarts(): void {
  unsavedDeferred.clear()
  for (const kind of ['local', 'session'] as const) {
    const target = storage(kind)
    for (const key of Object.keys(target)) {
      if (key.startsWith('kipu:pos:')) target.removeItem(key)
    }
  }
}

/**
 * Drops what only this tab remembers of the point of sale, after another tab
 * signed out. The stored carts are shared by every tab and stay.
 */
export function wipeTabCarts(): void {
  unsavedDeferred.clear()
  const target = storage('session')
  for (const key of Object.keys(target)) {
    if (key.startsWith('kipu:pos:')) target.removeItem(key)
  }
}

/**
 * One owner per cart across tabs, with the Web Locks API. Without it, every tab
 * is let in, and client_sale_id still stops a double charge.
 */
export function createCartLocks(
  manager: LockManager | undefined = globalThis.navigator?.locks,
) {
  const held = new Map<
    string,
    { release: () => void; timer?: ReturnType<typeof setTimeout> }
  >()

  return {
    async acquire(tenantId: string, id: string): Promise<boolean> {
      if (!manager) return true
      const name = cartKey(tenantId, id)
      const mine = held.get(name)
      if (mine) {
        clearTimeout(mine.timer)
        return true
      }
      return new Promise<boolean>((resolve) => {
        manager
          .request(name, { ifAvailable: true }, (lock) => {
            if (!lock) {
              resolve(held.has(name))
              return undefined
            }
            return new Promise<void>((release) => {
              held.set(name, { release })
              resolve(true)
            })
          })
          .catch(() => resolve(true))
      })
    },
    /** The carts some tab holds. Empty without Web Locks. */
    async owned(tenantId: string): Promise<Set<string>> {
      const prefix = cartKey(tenantId, '')
      try {
        const snapshot = await manager?.query()
        return new Set(
          snapshot?.held
            ?.map((lock) => lock.name ?? '')
            .filter((name) => name.startsWith(prefix))
            .map((name) => name.slice(prefix.length)),
        )
      } catch {
        return new Set()
      }
    },
    /** Deferred, so a remount that asks again keeps the lock it has. */
    release(tenantId: string, id: string): void {
      const name = cartKey(tenantId, id)
      const mine = held.get(name)
      if (!mine) return
      clearTimeout(mine.timer)
      mine.timer = setTimeout(() => {
        held.delete(name)
        mine.release()
      })
    },
  }
}
