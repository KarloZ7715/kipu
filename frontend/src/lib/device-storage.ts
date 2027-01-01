import { wipeSnapshots } from '@/lib/pos-catalog-db'

// What this device remembers per business. Every key carries the tenant ID
// right after its prefix, so another business's data can be told apart.

const DEVICE_PREFIX = 'kipu:device:'
// `kipu:pos:` is reserved for the point of sale's local carts. The longer
// prefixes go first, so the segment after them is the tenant ID.
const TENANT_PREFIXES = [
  DEVICE_PREFIX,
  'kipu:pos:cart:',
  'kipu:pos:paid:',
  'kipu:pos:active:',
  'kipu:pos:deferred:',
  'kipu:pos:',
  'kipu:purchase-draft:',
]

export type DevicePref = 'last-cashier' | 'register' | 'auto-print'

const prefKey = (tenantId: string, pref: DevicePref) =>
  `${DEVICE_PREFIX}${tenantId}:${pref}`

export function readDevicePref(
  tenantId: string,
  pref: DevicePref,
): string | null {
  try {
    return localStorage.getItem(prefKey(tenantId, pref))
  } catch {
    return null
  }
}

export function writeDevicePref(
  tenantId: string,
  pref: DevicePref,
  value: string,
): void {
  try {
    localStorage.setItem(prefKey(tenantId, pref), value)
  } catch {
    // Without storage the device just asks again.
  }
}

/**
 * The cashier who used this device last, among `userIds`. For the lock screen,
 * which knows the cashiers of the business but not its ID.
 */
export function readLastCashier(userIds: readonly string[]): string | null {
  try {
    for (const key of Object.keys(localStorage)) {
      if (!key.startsWith(DEVICE_PREFIX)) continue
      if (!key.endsWith(':last-cashier')) continue
      const userId = localStorage.getItem(key)
      if (userId && userIds.includes(userId)) return userId
    }
  } catch {
    // Without storage the first cashier is preselected.
  }
  return null
}

/** Removes what any business other than `tenantId` left on this device. */
export function wipeOtherTenants(tenantId: string): void {
  for (const open of [() => localStorage, () => sessionStorage]) {
    try {
      const storage = open()
      for (const key of Object.keys(storage)) {
        const prefix = TENANT_PREFIXES.find((p) => key.startsWith(p))
        if (prefix && key.slice(prefix.length).split(':')[0] !== tenantId) {
          storage.removeItem(key)
        }
      }
    } catch {
      // Nothing to wipe without storage.
    }
  }
  void wipeSnapshots(tenantId)
}
