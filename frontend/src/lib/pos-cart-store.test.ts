import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { wipeOtherTenants } from '@/lib/device-storage'
import {
  addCart,
  createCartLocks,
  hasPendingCarts,
  listCarts,
  markPaid,
  newCart,
  type PosCart,
  prunePaid,
  pushDeferred,
  readActiveCartId,
  readCart,
  saveCart,
  type SalePayload,
  takeDeferred,
  wipeCarts,
  writeActiveCartId,
} from '@/lib/pos-cart-store'
import { chargeCart } from '@/lib/pos-checkout'
import type { CatalogItem } from '@/lib/pos-catalog-db'
import type { Sale } from '@/lib/receipt'

/** Storage whose keys are enumerable, like the browser's. */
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

beforeEach(() => {
  vi.stubGlobal('localStorage', memoryStorage())
  vi.stubGlobal('sessionStorage', memoryStorage())
  vi.stubGlobal('BroadcastChannel', undefined)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

const withLine = (cart: PosCart = newCart()): PosCart => ({
  ...cart,
  lines: [
    {
      key: 'k',
      presentationId: 'pres',
      productId: 'prod',
      quantityRaw: '1',
      discount: null,
      picks: null,
      seenPriceCents: 100,
    },
  ],
})

const payload = (id: string): SalePayload => ({
  client_sale_id: id,
  session_id: 's',
  total_cents: 100_000,
  items: [{ presentation_id: 'pres', quantity: '1.000' }],
  payments: [
    { method: 'cash', amount_cents: 100_000, tendered_cents: 100_000 },
  ],
})

const sale = { id: 'sale', sale_number: 7 } as Sale

describe('carts', () => {
  it('keeps one client_sale_id from the start', () => {
    const cart = newCart()
    expect(cart.clientSaleId).toMatch(
      /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
    )
    addCart('t1', cart)
    saveCart('t1', withLine(cart))
    expect(readCart('t1', cart.clientSaleId)?.clientSaleId).toBe(
      cart.clientSaleId,
    )
    expect(listCarts('t1')).toHaveLength(1)
    expect(listCarts('t2')).toEqual([])
  })

  it('never brings a paid cart back', () => {
    const cart = withLine()
    addCart('t1', cart)
    markPaid('t1', cart.clientSaleId, 7)
    expect(saveCart('t1', cart)).toBe(false)
    expect(addCart('t1', cart)).toBe(false)
    expect(readCart('t1', cart.clientSaleId)).toBeNull()
    expect(listCarts('t1')).toEqual([])
  })

  it('does not recreate a removed cart, and prunes old markers', () => {
    expect(saveCart('t1', newCart())).toBe(false)
    markPaid('t1', 'old', 1, 0)
    markPaid('t1', 'new', 2, 100_000_000)
    prunePaid('t1', 100_000_000)
    expect(Object.keys(localStorage)).toEqual(['kipu:pos:paid:t1:new'])
  })

  it('keeps this business on identity checks and drops the others', () => {
    const mine = withLine()
    const other = withLine()
    addCart('t1', mine)
    addCart('t2', other)
    writeActiveCartId('t1', mine.clientSaleId)
    markPaid('t1', 'x', 1)
    wipeOtherTenants('t1')
    expect(readCart('t1', mine.clientSaleId)).not.toBeNull()
    expect(readActiveCartId('t1')).toBe(mine.clientSaleId)
    expect(Object.keys(localStorage)).toContain('kipu:pos:paid:t1:x')
    expect(readCart('t2', other.clientSaleId)).toBeNull()
  })

  it('warns about pending sales, and signing out removes them', () => {
    addCart('t1', newCart())
    expect(hasPendingCarts('t1')).toBe(false)
    addCart('t1', withLine())
    expect(hasPendingCarts('t1')).toBe(true)
    wipeCarts()
    expect(hasPendingCarts('t1')).toBe(false)
    expect(Object.keys(localStorage)).toEqual([])
  })
})

describe('chargeCart', () => {
  const stored = () => {
    const cart = withLine()
    addCart('t1', cart)
    return cart
  }

  it('stores the body before sending it, then drops the cart', async () => {
    const cart = stored()
    const body = payload(cart.clientSaleId)
    const result = await chargeCart('t1', cart.clientSaleId, body, async () => {
      expect(readCart('t1', cart.clientSaleId)?.attempt).toEqual(body)
      return sale
    })
    expect(result).toEqual({ status: 'paid', sale })
    expect(readCart('t1', cart.clientSaleId)).toBeNull()
    expect(
      await chargeCart('t1', cart.clientSaleId, body, async () => sale),
    ).toEqual({ status: 'gone' })
  })

  it('retries with the exact saved body until it knows the outcome', async () => {
    const cart = stored()
    const body = payload(cart.clientSaleId)
    const sent: SalePayload[] = []
    const failing = (error: unknown) => async (b: SalePayload) => {
      sent.push(b)
      throw error
    }
    for (const error of [
      new TypeError('offline'),
      { statusCode: 502 },
      // A retry answered before the server looked for the sale.
      { statusCode: 401 },
    ]) {
      const result = await chargeCart(
        't1',
        cart.clientSaleId,
        { ...body, total_cents: 1 },
        failing(error),
      )
      expect(result.status).toBe('unconfirmed')
      // The first call sends what it was given.
      body.total_cents = 1
    }
    expect(sent[1]).toEqual(sent[0])
    expect(sent[2]).toEqual(sent[0])
    expect(readCart('t1', cart.clientSaleId)?.attempt).toEqual(sent[0])
  })

  it('knows a busy PIN check from a lost answer', async () => {
    const busy = { statusCode: 503, detail: 'The server is busy. Try again.' }
    const fail = (error: unknown) => async () => {
      throw error
    }
    const cart = stored()
    const body = payload(cart.clientSaleId)
    const charge = (error: unknown) =>
      chargeCart('t1', cart.clientSaleId, body, fail(error))

    // Nothing was written: the cart is free to charge again.
    expect((await charge(busy)).status).toBe('rejected')
    expect(readCart('t1', cart.clientSaleId)?.attempt).toBeNull()
    // Any other 503 says nothing about the sale.
    expect((await charge({ statusCode: 503 })).status).toBe('unconfirmed')
    // And a busy retry says nothing about that first attempt.
    expect((await charge(busy)).status).toBe('unconfirmed')
    expect(readCart('t1', cart.clientSaleId)?.attempt).toEqual(body)
  })

  it('unlocks the cart after a rejection', async () => {
    const cart = stored()
    const result = await chargeCart(
      't1',
      cart.clientSaleId,
      payload(cart.clientSaleId),
      async () => {
        throw { statusCode: 409, detail: 'sale total changed' }
      },
    )
    expect(result.status).toBe('rejected')
    expect(readCart('t1', cart.clientSaleId)?.attempt).toBeNull()
  })

  it('treats a reused client_sale_id as paid', async () => {
    const cart = stored()
    await chargeCart(
      't1',
      cart.clientSaleId,
      payload(cart.clientSaleId),
      async () => {
        throw {
          statusCode: 409,
          problemErrors: [
            { location: 'body.client_sale_id', value: { sale_number: 3 } },
          ],
        }
      },
    )
    expect(readCart('t1', cart.clientSaleId)).toBeNull()
    expect(saveCart('t1', cart)).toBe(false)
  })
})

describe('cart locks', () => {
  /** Grants a name to one holder at a time. */
  const manager = () => {
    const taken = new Set<string>()
    return {
      request: async (
        name: string,
        _options: unknown,
        callback: (lock: unknown) => Promise<void> | undefined,
      ) => {
        if (taken.has(name)) return callback(null)
        taken.add(name)
        await callback({ name })
        taken.delete(name)
      },
    } as unknown as LockManager
  }

  it('lets one tab own a cart, and keeps it through a remount', async () => {
    const shared = manager()
    const first = createCartLocks(shared)
    const second = createCartLocks(shared)
    expect(await first.acquire('t1', 'c')).toBe(true)
    expect(await second.acquire('t1', 'c')).toBe(false)

    first.release('t1', 'c')
    expect(await first.acquire('t1', 'c')).toBe(true)
    expect(await second.acquire('t1', 'c')).toBe(false)

    first.release('t1', 'c')
    await new Promise((resolve) => setTimeout(resolve, 5))
    expect(await second.acquire('t1', 'c')).toBe(true)
  })
})

describe('scans deferred to the next sale', () => {
  const item = (id: string) => ({ presentation_id: id }) as CatalogItem

  it('survive a reload of the tab, per tenant, and are taken once', async () => {
    pushDeferred('t1', [item('a')])
    pushDeferred('t1', [item('b')])
    pushDeferred('t2', [item('c')])

    vi.resetModules()
    const reloaded = await import('@/lib/pos-cart-store')

    expect(reloaded.takeDeferred('t1')).toEqual([item('a'), item('b')])
    expect(reloaded.takeDeferred('t1')).toEqual([])
    expect(reloaded.takeDeferred('t2')).toEqual([item('c')])
  })

  it('are kept in memory when the tab cannot store them', () => {
    sessionStorage.setItem = () => {
      throw new Error('QuotaExceededError')
    }
    pushDeferred('t1', [item('a')])
    expect(takeDeferred('t1')).toEqual([item('a')])
    expect(takeDeferred('t1')).toEqual([])
  })

  it('are wiped with another business and on sign-out', () => {
    pushDeferred('t1', [item('a')])
    pushDeferred('t2', [item('b')])
    wipeOtherTenants('t1')
    expect(takeDeferred('t2')).toEqual([])
    expect(takeDeferred('t1')).toEqual([item('a')])

    pushDeferred('t1', [item('a')])
    wipeCarts()
    expect(takeDeferred('t1')).toEqual([])
  })
})
