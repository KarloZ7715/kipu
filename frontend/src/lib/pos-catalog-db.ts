// The device's copy of what can be sold, so scanning and searching never wait
// for the server. It holds no costs and no personal data.
import type { components } from '@/api/schema'
import type { TaxRegime } from '@/lib/pos-math'

export type CatalogItem = components['schemas']['LookupResultBody']

export type CatalogSnapshot = {
  tenantId: string
  etag: string
  generatedAt: string
  taxRegime: TaxRegime
  items: CatalogItem[]
}

const DB_NAME = 'kipu-pos'
const STORE = 'catalog'

/** Used where IndexedDB is missing or fails, such as some private windows. */
const memory = new Map<string, CatalogSnapshot>()
/** Grows on a full wipe, so a download that started before it is not saved. */
let generation = 0


function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DB_NAME, 1)
    request.onupgradeneeded = () => {
      request.result.createObjectStore(STORE, { keyPath: 'tenantId' })
    }
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
    request.onblocked = () => reject(new Error('IndexedDB is blocked'))
  })
}

async function run<T>(
  mode: IDBTransactionMode,
  work: (store: IDBObjectStore) => IDBRequest<T>,
): Promise<T> {
  const db = await open()
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE, mode)
      const request = work(tx.objectStore(STORE))
      tx.oncomplete = () => resolve(request.result)
      tx.onerror = () => reject(tx.error)
      tx.onabort = () => reject(tx.error)
    })
  } finally {
    db.close()
  }
}

export async function loadSnapshot(
  tenantId: string,
): Promise<CatalogSnapshot | null> {
  try {
    const found = await run<CatalogSnapshot | undefined>('readonly', (store) =>
      store.get(tenantId),
    )
    return found ?? memory.get(tenantId) ?? null
  } catch {
    return memory.get(tenantId) ?? null
  }
}

export async function saveSnapshot(snapshot: CatalogSnapshot): Promise<void> {
  memory.set(snapshot.tenantId, snapshot)
  try {
    await run('readwrite', (store) => store.put(snapshot))
    // The disk copy is the newer one now.
    memory.delete(snapshot.tenantId)
  } catch {
    // The memory copy lasts as long as the page.
  }
}

/**
 * Drops the copies this page holds in memory, after another tab signed out, and
 * keeps a download on its way from being saved.
 */
export function forgetSnapshots(): void {
  generation += 1
  memory.clear()
}

/** Removes every snapshot but `keepTenantId`'s. */
export async function wipeSnapshots(keepTenantId?: string): Promise<void> {
  // Every identity check keeps one business; only signing out keeps none.
  if (keepTenantId === undefined) generation += 1
  for (const key of memory.keys()) {
    if (key !== keepTenantId) memory.delete(key)
  }
  try {
    const keys = await run<IDBValidKey[]>('readonly', (store) =>
      store.getAllKeys(),
    )
    for (const key of keys) {
      if (key !== keepTenantId) {
        await run('readwrite', (store) => store.delete(key))
      }
    }
  } catch {
    // Nothing on disk to remove.
  }
}

export type CatalogResponse =
  | { status: 304 }
  | {
      status: 200
      etag: string
      generatedAt: string
      taxRegime: TaxRegime
      items: CatalogItem[]
    }

/** Downloads the catalog only if it changed since `current`. */
export async function syncCatalog(
  tenantId: string,
  current: CatalogSnapshot | null,
  fetchCatalog: (etag: string | null) => Promise<CatalogResponse>,
): Promise<CatalogSnapshot> {
  const started = generation
  const response = await fetchCatalog(current?.etag || null)
  if (response.status === 304) {
    if (current) return current
    throw new Error('Unexpected 304 without a local catalog')
  }
  const snapshot: CatalogSnapshot = {
    tenantId,
    etag: response.etag,
    generatedAt: response.generatedAt,
    taxRegime: response.taxRegime,
    items: response.items,
  }
  if (started === generation) await saveSnapshot(snapshot)
  return snapshot
}

export function normalizeText(value: string): string {
  return value
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .trim()
}

export type CatalogIndex = {
  byBarcode: Map<string, CatalogItem>
  byPresentation: Map<string, CatalogItem>
  byProduct: Map<string, CatalogItem[]>
  /** Matches every word of the query in the product and presentation names. */
  search: (query: string, limit?: number) => CatalogItem[]
}

export function buildCatalogIndex(items: CatalogItem[]): CatalogIndex {
  const byBarcode = new Map<string, CatalogItem>()
  const byPresentation = new Map<string, CatalogItem>()
  const byProduct = new Map<string, CatalogItem[]>()
  const texts: [string, CatalogItem][] = []
  for (const item of items) {
    // The whole code: a prefix such as 20 never means a weight.
    if (item.barcode) byBarcode.set(item.barcode, item)
    byPresentation.set(item.presentation_id, item)
    const siblings = byProduct.get(item.product_id)
    if (siblings) siblings.push(item)
    else byProduct.set(item.product_id, [item])
    texts.push([
      normalizeText(`${item.product_name} ${item.presentation_name}`),
      item,
    ])
  }

  const search = (query: string, limit = 8) => {
    const needle = normalizeText(query)
    if (!needle) return []
    const words = needle.split(/\s+/)
    const first: CatalogItem[] = []
    const rest: CatalogItem[] = []
    for (const [text, item] of texts) {
      if (!words.every((word) => text.includes(word))) continue
      if (text.startsWith(needle)) first.push(item)
      else rest.push(item)
      if (first.length >= limit) break
    }
    return first.concat(rest).slice(0, limit)
  }

  return { byBarcode, byPresentation, byProduct, search }
}
