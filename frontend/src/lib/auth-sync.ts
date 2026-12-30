// Tells the other tabs that the session cookie they share now belongs to someone
// else, or to nobody.

const CHANNEL = 'kipu-auth-sync'
/** Also the key of the `storage` event used where BroadcastChannel fails. */
const STORAGE_KEY = 'kipu:auth-sync'

export type AuthEventType = 'switch' | 'logout'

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
    if (message?.type !== 'switch' && message?.type !== 'logout') return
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
