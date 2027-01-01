import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { isSecretEntry } from '@/hooks/use-scan-queue'
import { forgetSession } from '@/lib/auth-sync'
import { readLastCashier, writeDevicePref } from '@/lib/device-storage'
import { deviceLoginErrorMessage, pinSwitchErrorMessage } from '@/lib/pin-errors'
import { pushDeferred, takeDeferred } from '@/lib/pos-cart-store'
import type { CatalogItem } from '@/lib/pos-catalog-db'
import { rememberPrincipal, readCachedPrincipal } from '@/lib/principal-cache'
import {
  isUnconfirmed,
  PIN_BUSY_MESSAGE,
  pinErrorMessage,
} from '@/lib/write-errors'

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
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('a session ended in another tab', () => {
  const principal = {
    user_id: 'u1',
    tenant_id: 't1',
    full_name: 'Marta',
    role: 'cashier' as const,
    enabled_modules: [],
    policy_acceptance_required: false,
    device: null,
  }

  beforeEach(() => {
    rememberPrincipal(principal)
    localStorage.setItem('kipu:pos:cart:t1:c1', '{}')
    sessionStorage.setItem('kipu:pos:active:t1', 'c1')
    sessionStorage.setItem('kipu:purchase-draft:t1:u1', '{}')
    pushDeferred('t1', [{} as CatalogItem])
  })

  it('keeps held sales and purchase drafts on a lock', () => {
    forgetSession('lock')
    expect(readCachedPrincipal()).toBeNull()
    expect(sessionStorage.getItem('kipu:purchase-draft:t1:u1')).toBe('{}')
    expect(sessionStorage.getItem('kipu:pos:active:t1')).toBe('c1')
    expect(takeDeferred('t1')).toHaveLength(1)
    expect(localStorage.getItem('kipu:pos:cart:t1:c1')).toBe('{}')
  })

  it('forgets what only this tab holds on a logout', () => {
    forgetSession('logout')
    expect(sessionStorage.getItem('kipu:purchase-draft:t1:u1')).toBeNull()
    expect(sessionStorage.getItem('kipu:pos:active:t1')).toBeNull()
    expect(takeDeferred('t1')).toEqual([])
    // The stored carts may already be of a later user: the tab that signed out
    // is the one that wipes them.
    expect(localStorage.getItem('kipu:pos:cart:t1:c1')).toBe('{}')
  })
})

describe('PIN typing and the barcode scanner', () => {
  const field = (type: string, pin = false) => ({
    type,
    hasAttribute: (name: string) => pin && name === 'data-pin',
  })

  it('leaves a PIN and a password to their field', () => {
    for (const pin of ['1357', '482915']) {
      expect(isSecretEntry(field('text', true), pin)).toBe(true)
    }
    expect(isSecretEntry(field('password'), 'clave-larga-1')).toBe(true)
  })

  it('still reads a scan anywhere else, and one too long to be a PIN', () => {
    expect(isSecretEntry(field('text', true), '7701234567890')).toBe(false)
    expect(isSecretEntry(field('text'), '1357')).toBe(false)
    expect(isSecretEntry(null, '1357')).toBe(false)
  })
})

describe('a busy PIN check', () => {
  const busy = { statusCode: 503, detail: 'The server is busy. Try again.' }

  it('can be retried, unlike any other server failure', () => {
    expect(isUnconfirmed(busy)).toBe(false)
    expect(pinErrorMessage(busy)).toBe(PIN_BUSY_MESSAGE)
    expect(pinSwitchErrorMessage(busy)).toBe(PIN_BUSY_MESSAGE)
    for (const error of [{ statusCode: 500 }, { statusCode: 503 }]) {
      expect(isUnconfirmed(error)).toBe(true)
      expect(pinErrorMessage(error)).toBeNull()
    }
  })
})

describe('deviceLoginErrorMessage', () => {
  it('tells a locked PIN from a device with too many attempts', () => {
    const locked = {
      statusCode: 429,
      detail:
        'Too many failed attempts. Try again later or log in with a password.',
    }
    const limited = {
      statusCode: 429,
      detail: 'Too many login attempts. Try again later.',
    }
    expect(deviceLoginErrorMessage(locked)).toContain('PIN bloqueado')
    expect(deviceLoginErrorMessage(limited)).toContain('en este equipo')
  })

  it('tells a wrong PIN from a suspended account', () => {
    expect(
      deviceLoginErrorMessage({ statusCode: 403, detail: 'Invalid PIN.' }),
    ).toContain('PIN incorrecto')
    expect(
      deviceLoginErrorMessage({
        statusCode: 403,
        detail: 'This account is suspended.',
      }),
    ).toContain('suspendida')
  })
})

describe('readLastCashier', () => {
  it('finds the one of these cashiers, whatever the business', () => {
    expect(readLastCashier(['ana'])).toBeNull()
    writeDevicePref('t1', 'last-cashier', 'luis')
    writeDevicePref('t2', 'last-cashier', 'ana')
    writeDevicePref('t2', 'register', 'sara')
    expect(readLastCashier(['ana', 'sara'])).toBe('ana')
    expect(readLastCashier(['sara'])).toBeNull()
  })
})
