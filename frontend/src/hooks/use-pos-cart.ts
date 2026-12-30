import { useCallback, useEffect, useRef, useState } from 'react'
import {
  addCart,
  createCartLocks,
  listCarts,
  newCart,
  type PosCart,
  prunePaid,
  readActiveCartId,
  readCart,
  removeCart,
  saveCart,
  subscribePaid,
  writeActiveCartId,
} from '@/lib/pos-cart-store'

// One per tab, so leaving and returning to the screen keeps the lock.
const locks = createCartLocks()

export type CartState =
  | { status: 'loading' }
  /** Another tab owns the cart this one was showing. */
  | { status: 'elsewhere' }
  | { status: 'ready'; cart: PosCart }

/** The cart this tab is working on, stored on every change. */
export function usePosCart(tenantId: string, onPaidElsewhere: () => void) {
  const [state, setState] = useState<CartState>({ status: 'loading' })
  const cartId = useRef<string | null>(null)
  const paidElsewhere = useRef(onPaidElsewhere)

  useEffect(() => {
    paidElsewhere.current = onPaidElsewhere
  }, [onPaidElsewhere])

  const show = useCallback(
    (cart: PosCart) => {
      cartId.current = cart.clientSaleId
      writeActiveCartId(tenantId, cart.clientSaleId)
      setState({ status: 'ready', cart })
    },
    [tenantId],
  )

  /** Starts an empty cart, optionally already holding something. */
  const startNew = useCallback(
    (fill: (cart: PosCart) => PosCart = (cart) => cart) => {
      if (cartId.current) locks.release(tenantId, cartId.current)
      const cart = fill(newCart())
      addCart(tenantId, cart)
      // Nobody else can know this ID yet.
      void locks.acquire(tenantId, cart.clientSaleId)
      show(cart)
    },
    [tenantId, show],
  )

  const open = useCallback(
    async (isCancelled: () => boolean) => {
      prunePaid(tenantId)
      const activeId = readActiveCartId(tenantId)
      const active = activeId ? readCart(tenantId, activeId) : null
      if (active) {
        const mine = await locks.acquire(tenantId, active.clientSaleId)
        if (isCancelled()) return
        if (mine) show(active)
        else {
          cartId.current = null
          setState({ status: 'elsewhere' })
        }
        return
      }
      // A cart left by a closed tab comes back; empty ones are dropped.
      for (const cart of listCarts(tenantId)) {
        const mine = await locks.acquire(tenantId, cart.clientSaleId)
        if (isCancelled()) return
        if (!mine) continue
        if (cart.lines.length > 0 || cart.attempt) {
          show(cart)
          return
        }
        removeCart(tenantId, cart.clientSaleId)
        locks.release(tenantId, cart.clientSaleId)
      }
      startNew()
    },
    [tenantId, show, startNew],
  )

  useEffect(() => {
    let cancelled = false
    // A tick later, so a remount's first run does nothing.
    void Promise.resolve().then(() => {
      if (!cancelled) return open(() => cancelled)
    })
    return () => {
      cancelled = true
      if (cartId.current) locks.release(tenantId, cartId.current)
    }
  }, [tenantId, open])

  useEffect(
    () =>
      subscribePaid(tenantId, (id) => {
        if (id !== cartId.current) return
        startNew()
        paidElsewhere.current()
      }),
    [tenantId, startNew],
  )

  /** Applies a change. A cart with a charge in doubt does not change. */
  const update = useCallback(
    (change: (cart: PosCart) => PosCart) => {
      const id = cartId.current
      const stored = id ? readCart(tenantId, id) : null
      if (!stored || stored.attempt) return false
      const next = change(stored)
      // Without storage the cart still works until the page closes.
      saveCart(tenantId, next)
      setState({ status: 'ready', cart: next })
      return true
    },
    [tenantId],
  )

  /** Rereads what charging wrote. */
  const reload = useCallback(() => {
    const id = cartId.current
    const stored = id ? readCart(tenantId, id) : null
    if (stored) setState({ status: 'ready', cart: stored })
  }, [tenantId])

  const retry = useCallback(() => void open(() => false), [open])

  return { state, update, reload, startNew, retry }
}
