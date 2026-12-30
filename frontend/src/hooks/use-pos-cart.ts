import { useCallback, useEffect, useRef, useState } from 'react'
import {
  addCart,
  createCartLocks,
  discardCart,
  holdCart,
  listCarts,
  listWaitingCarts,
  newCart,
  type PosCart,
  prunePaid,
  readActiveCartId,
  readCart,
  removeCart,
  renameCart,
  saveCart,
  subscribeHeld,
  subscribePaid,
  switchCart,
  type SwitchResult,
  unholdCart,
  writeActiveCartId,
} from '@/lib/pos-cart-store'

// One per tab, so leaving and returning to the screen keeps the lock.
const locks = createCartLocks()

export type CartState =
  | { status: 'loading' }
  /** Another tab owns the cart this one was showing. */
  | { status: 'elsewhere' }
  | { status: 'ready'; cart: PosCart }

export type ResumeResult =
  | 'resumed'
  | 'elsewhere'
  | Exclude<SwitchResult['status'], 'switched'>

/** The cart this tab is working on, stored on every change. */
export function usePosCart(tenantId: string, onPaidElsewhere: () => void) {
  const [state, setState] = useState<CartState>({ status: 'loading' })
  const cartId = useRef<string | null>(null)
  const paidElsewhere = useRef(onPaidElsewhere)
  const [waiting, setWaiting] = useState<PosCart[]>([])
  const listing = useRef(0)

  /** Rereads the sales waiting beside this one. */
  const refreshWaiting = useCallback(async () => {
    const turn = ++listing.current
    const owned = await locks.owned(tenantId)
    if (turn === listing.current) {
      setWaiting(listWaitingCarts(tenantId, cartId.current, owned))
    }
  }, [tenantId])

  useEffect(() => {
    paidElsewhere.current = onPaidElsewhere
  }, [onPaidElsewhere])

  const show = useCallback(
    (cart: PosCart) => {
      cartId.current = cart.clientSaleId
      writeActiveCartId(tenantId, cart.clientSaleId)
      setState({ status: 'ready', cart })
      void refreshWaiting()
    },
    [tenantId, refreshWaiting],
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
        if (mine) {
          const unheld = active.heldAt
            ? unholdCart(tenantId, active.clientSaleId)
            : null
          show(unheld ?? active)
        } else {
          cartId.current = null
          setState({ status: 'elsewhere' })
          void refreshWaiting()
        }
        return
      }
      // A cart left by a closed tab comes back; empty ones are dropped.
      // Held sales wait in the strip until the cashier picks one.
      for (const cart of listCarts(tenantId).filter((c) => !c.heldAt)) {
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
    [tenantId, show, startNew, refreshWaiting],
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
    () => subscribeHeld(tenantId, () => void refreshWaiting()),
    [tenantId, refreshWaiting],
  )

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

  /** Sets the cart aside and starts an empty one. */
  const hold = useCallback(() => {
    const id = cartId.current
    if (!id || !holdCart(tenantId, id)) return false
    startNew()
    return true
  }, [tenantId, startNew])

  /** Brings a waiting cart on screen, setting aside the one there. */
  const resume = useCallback(
    async (id: string): Promise<ResumeResult> => {
      if (!(await locks.acquire(tenantId, id))) return 'elsewhere'
      const currentId = cartId.current
      const result = switchCart(tenantId, currentId, id)
      if (result.status !== 'switched') {
        if (id !== currentId) locks.release(tenantId, id)
        void refreshWaiting()
        return result.status
      }
      if (currentId && currentId !== id) locks.release(tenantId, currentId)
      show(result.cart)
      return 'resumed'
    },
    [tenantId, show, refreshWaiting],
  )

  const rename = useCallback(
    (id: string, label: string) => {
      renameCart(tenantId, id, label)
      if (id === cartId.current) reload()
      void refreshWaiting()
    },
    [tenantId, reload, refreshWaiting],
  )

  /** Discards a waiting cart, reporting why if it cannot be removed. */
  const discard = useCallback(
    async (
      id: string,
    ): Promise<'discarded' | 'elsewhere' | 'gone' | 'blocked'> => {
      if (id === cartId.current) return 'blocked'
      if (!readCart(tenantId, id)) {
        void refreshWaiting()
        return 'gone'
      }
      if (!(await locks.acquire(tenantId, id))) return 'elsewhere'
      const stored = readCart(tenantId, id)
      let result: 'discarded' | 'gone' | 'blocked'
      if (!stored) result = 'gone'
      else if (stored.attempt) result = 'blocked'
      else result = discardCart(tenantId, id) ? 'discarded' : 'gone'
      locks.release(tenantId, id)
      void refreshWaiting()
      return result
    },
    [tenantId, refreshWaiting],
  )

  return {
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
  }
}
