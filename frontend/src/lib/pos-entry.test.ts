import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  createAuthMessageHandler,
  type AuthEventType,
} from '@/lib/auth-sync'
import {
  readDevicePref,
  wipeOtherTenants,
  writeDevicePref,
} from '@/lib/device-storage'
import { bottomNavItems, homePath, isNavActive } from '@/lib/nav'
import { pinSwitchErrorMessage } from '@/lib/pin-errors'
import { resolveShiftGate } from '@/lib/shift-gate'

/** Storage whose keys are enumerable, like the browser's. */
function memoryStorage(): Storage {
  const methods = {
    getItem(this: Record<string, string>, key: string) {
      return this[key] ?? null
    },
    setItem(this: Record<string, string>, key: string, value: string) {
      this[key] = value
    },
    removeItem(this: Record<string, string>, key: string) {
      delete this[key]
    },
  }
  return Object.create(methods) as Storage
}

beforeEach(() => {
  vi.stubGlobal('localStorage', memoryStorage())
  vi.stubGlobal('sessionStorage', memoryStorage())
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('bottom navigation', () => {
  const labels = (role: Parameters<typeof bottomNavItems>[0]) =>
    bottomNavItems(role).map((item) => item.label)

  it('shows each role its own items', () => {
    expect(labels('owner')).toEqual(['Vender', 'Caja', 'Inventario', 'Más'])
    expect(labels('admin')).toEqual(labels('owner'))
    expect(labels('cashier')).toEqual(['Vender', 'Caja', 'Catálogo'])
    expect(labels('warehouse')).toEqual(['Inventario', 'Compras', 'Catálogo'])
  })

  it('highlights "Más" for the sections inside it', () => {
    for (const path of [
      '/catalogo/productos',
      '/compras',
      '/compras/nueva',
      '/negocio/usuarios',
    ]) {
      expect(isNavActive('more', path)).toBe(true)
    }
    for (const path of ['/vender', '/caja', '/inventario/alertas']) {
      expect(isNavActive('more', path)).toBe(false)
    }
  })

  it('starts each role where it works', () => {
    expect(homePath('cashier')).toBe('/vender')
    expect(homePath('warehouse')).toBe('/inventario/alertas')
  })
})

describe('messages from other tabs', () => {
  it('runs once per message and ignores its own and foreign ones', () => {
    const seen: AuthEventType[] = []
    const handle = createAuthMessageHandler((type) => seen.push(type), 'me')
    const switched = { type: 'switch', id: '1', source: 'other' }
    // The channel and the storage event both deliver it.
    handle(switched)
    handle(switched)
    handle({ type: 'logout', id: '2', source: 'other' })
    handle({ type: 'logout', id: '3', source: 'me' })
    handle({ type: 'nope', id: '4', source: 'other' })
    handle({ type: 'lock', id: '5', source: 'other' })
    handle(null)
    expect(seen).toEqual(['switch', 'logout', 'lock'])
  })
})

describe('device preferences', () => {
  it('keeps the last cashier of each business apart', () => {
    writeDevicePref('t1', 'last-cashier', 'ana')
    writeDevicePref('t2', 'last-cashier', 'luis')
    expect(readDevicePref('t1', 'last-cashier')).toBe('ana')
    expect(readDevicePref('t2', 'last-cashier')).toBe('luis')
  })

  it('wipes what another business left, and nothing else', () => {
    writeDevicePref('t1', 'register', 'r1')
    writeDevicePref('t2', 'register', 'r2')
    localStorage.setItem('kipu:pos:t1:cart', '[]')
    localStorage.setItem('kipu:receipt-paper', '58')
    sessionStorage.setItem('kipu:purchase-draft:t1:u1', '{}')
    wipeOtherTenants('t2')
    expect(Object.keys(localStorage).sort()).toEqual([
      'kipu:device:t2:register',
      'kipu:receipt-paper',
    ])
    expect(Object.keys(sessionStorage)).toEqual([])
  })
})

describe('pinSwitchErrorMessage', () => {
  it('tells a wrong PIN from a locked one and from no answer', () => {
    expect(pinSwitchErrorMessage({ statusCode: 403 })).toBe(
      'PIN incorrecto. Vuelve a escribirlo.',
    )
    expect(pinSwitchErrorMessage({ statusCode: 429 })).toContain('bloqueado')
    expect(pinSwitchErrorMessage(new TypeError())).toContain('conectar')
  })
})

describe('resolveShiftGate', () => {
  const register = (id: string, open = false, active = true) => ({
    id,
    name: id,
    location_id: 'l',
    location_name: 'Local',
    is_active: active,
    open_session: open
      ? {
          id: `s-${id}`,
          opened_by: 'u',
          opened_by_name: 'Ana',
          opened_at: '2026-01-01T08:00:00Z',
          opening_cash_cents: 0,
        }
      : null,
  })
  type Registers = Parameters<typeof resolveShiftGate>[0]
  const gate = (
    registers: unknown[],
    saved: string | null = null,
    linked: string | null = null,
  ) => resolveShiftGate(registers as Registers, saved, linked)

  it('has nothing to open without an active register', () => {
    expect(gate([]).kind).toBe('no-register')
    expect(gate([register('a', false, false)]).kind).toBe('no-register')
  })

  it('asks to open a shift when none is open', () => {
    expect(gate([register('a'), register('b')], 'a').kind).toBe('closed')
  })

  it('takes the only open shift, whatever was saved', () => {
    expect(gate([register('a', true), register('b')], 'b')).toMatchObject({
      kind: 'ready',
      register: { id: 'a' },
    })
  })

  it('asks which of several, until one of them is saved', () => {
    const open = [register('a', true), register('b', true)]
    expect(gate(open).kind).toBe('choose')
    expect(gate(open, 'gone').kind).toBe('choose')
    expect(gate(open, 'b')).toMatchObject({
      kind: 'ready',
      register: { id: 'b' },
    })
  })

  it('does not enter another shift when the register of the device is closed', () => {
    const registers = [register('a', true), register('b')]
    // A PIN login saves the register of the device before the gate reads it.
    for (const saved of ['b', null, 'gone']) {
      expect(gate(registers, saved, 'b')).toMatchObject({
        kind: 'linked-closed',
        register: { id: 'b' },
        closed: [{ id: 'b' }],
        open: [{ id: 'a' }],
      })
    }
  })

  it('stays in the open shift the cashier moved to', () => {
    expect(
      gate([register('a', true), register('b')], 'a', 'b'),
    ).toMatchObject({ kind: 'ready', register: { id: 'a' } })
  })

  it('takes the register of the device when it is open', () => {
    const open = [register('a', true), register('b', true)]
    expect(gate(open, null, 'b')).toMatchObject({
      kind: 'ready',
      register: { id: 'b' },
    })
    expect(gate(open, 'a', 'b')).toMatchObject({ register: { id: 'a' } })
  })

  it('offers the register of the device first when no shift is open', () => {
    const closed = [register('a'), register('b')]
    expect(gate(closed, 'a', 'b')).toMatchObject({
      kind: 'closed',
      linkedId: 'b',
    })
    expect(gate(closed, 'a', 'gone')).toMatchObject({ linkedId: null })
  })
})
