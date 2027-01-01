// Tells the other tabs that the session cookie they share now belongs to someone
// else, or to nobody.
import { wipeTabCarts } from '@/lib/pos-cart-store'
import { forgetSnapshots } from '@/lib/pos-catalog-db'
import { forgetPrincipal } from '@/lib/principal-cache'
import { clearAllDrafts } from '@/lib/purchase-draft'

const CHANNEL = 'kipu-auth-sync'
/** Also the key of the `storage` event used where BroadcastChannel fails. */
const STORAGE_KEY = 'kipu:auth-sync'

/**
 * `lock` ends the session and keeps what the device holds: locking the register,
 * or a session that expired. `logout` also means the held sales and purchase
 * drafts were wiped.
 */
export type AuthEventType = 'switch' | 'lock' | 'logout'

const EVENT_TYPES: readonly unknown[] = [
  'switch',
  'lock',
  'logout',
] satisfies AuthEventType[]

type AuthMessage = { type: AuthEventType; id: string; source: string }

const randomId = () => `${Date.now()}-${Math.random().toString(36).slice(2)}`
const TAB_ID = randomId()

export function publishAuthEvent(type: AuthEventType): void {
  const message: AuthMessage = { type, id: randomId(), source: TAB_ID }
  try {
    const channel = new BroadcastChannel(CHANNEL)
    channel.postMessage(message)
    channel.close()
  } catch {
    // The storage event below still reaches the other tabs.
  }
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(message))
    localStorage.removeItem(STORAGE_KEY)
  } catch {
    // Without storage only the channel is left.
  }
}

/**
 * A handler that calls `onEvent` once per message from another tab, although
 * each one arrives both through the channel and through storage.
 */
export function createAuthMessageHandler(
  onEvent: (type: AuthEventType) => void,
  ownTab: string = TAB_ID,
): (data: unknown) => void {
  let lastId = ''
  return (data) => {
    const message = data as Partial<AuthMessage> | null
    if (!message?.type || !EVENT_TYPES.includes(message.type)) return
    if (!message.id || message.id === lastId || message.source === ownTab) {
      return
    }
    lastId = message.id
    onEvent(message.type)
  }
}

export function subscribeAuthEvents(
  onEvent: (type: AuthEventType) => void,
): () => void {
  const handle = createAuthMessageHandler(onEvent)
  let channel: BroadcastChannel | null = null
  try {
    channel = new BroadcastChannel(CHANNEL)
    channel.onmessage = (event) => handle(event.data)
  } catch {
    // Older browsers rely on the storage event.
  }
  const onStorage = (event: StorageEvent) => {
    if (event.key !== STORAGE_KEY || !event.newValue) return
    try {
      handle(JSON.parse(event.newValue))
    } catch {
      // Not one of our messages.
    }
  }
  window.addEventListener('storage', onStorage)
  return () => {
    channel?.close()
    window.removeEventListener('storage', onStorage)
  }
}

/**
 * What this tab forgets when another one ends the session. It never wipes the
 * stored carts: a tab that wakes up late would take those of a later user. The
 * tab that signs out does that itself.
 */
export function forgetSession(type: 'lock' | 'logout'): void {
  forgetPrincipal()
  if (type === 'logout') {
    clearAllDrafts()
    wipeTabCarts()
    forgetSnapshots()
  }
}
