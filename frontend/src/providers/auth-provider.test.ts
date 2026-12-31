import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ GET: vi.fn(), POST: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api, API_URL: '/api' }))
const publish = vi.hoisted(() => vi.fn())
vi.mock('@/lib/auth-sync', () => ({ publishAuthEvent: publish }))

const { authProvider } = await import('@/providers/auth-provider')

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

const marta = {
  user_id: 'u1',
  tenant_id: 't1',
  full_name: 'Marta',
  role: 'owner',
  enabled_modules: [],
  device: null,
}
const answer = (status: number, data?: unknown) => ({
  data,
  response: { ok: status < 300, status },
})
const offline = () => api.GET.mockRejectedValue(new TypeError('fetch failed'))
const signedOut = { authenticated: false, redirectTo: '/login' }

beforeEach(async () => {
  vi.stubGlobal('localStorage', memoryStorage())
  vi.stubGlobal('sessionStorage', memoryStorage())
  api.GET.mockResolvedValue(answer(200, marta))
  await authProvider.check({})
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.resetAllMocks()
})

describe('authProvider without a connection', () => {
  it('stays signed in as the last confirmed user', async () => {
    offline()
    expect(await authProvider.check({})).toEqual({ authenticated: true })
    expect(await authProvider.getIdentity?.()).toEqual(marta)
    expect(await authProvider.getPermissions?.({})).toBe('owner')
  })

  it('stays signed in as the last confirmed user on a 503', async () => {
    api.GET.mockResolvedValue(answer(503))
    expect(await authProvider.check({})).toEqual({ authenticated: true })
    expect(await authProvider.getIdentity?.()).toEqual(marta)
  })

  it('remembers the trusted device of the session', async () => {
    const device = { id: 'd1', name: 'Mostrador', cash_register_id: 'r1' }
    api.GET.mockResolvedValue(answer(200, { ...marta, device }))
    await authProvider.check({})
    offline()
    expect(await authProvider.getIdentity?.()).toMatchObject({ device })
  })

  it('forgets the user on a 401', async () => {
    api.GET.mockResolvedValue(answer(401))
    expect(await authProvider.check({})).toEqual(signedOut)
    offline()
    expect(await authProvider.check({})).toEqual(signedOut)
  })

  it('forgets the user when any request is answered with 401', async () => {
    await authProvider.onError({ statusCode: 401 })
    offline()
    expect(await authProvider.check({})).toEqual(signedOut)
  })

  it('forgets the user on sign out, but not when signing out fails', async () => {
    api.POST.mockRejectedValue(new TypeError('fetch failed'))
    await authProvider.logout({})
    offline()
    expect(await authProvider.check({})).toEqual({ authenticated: true })
    api.POST.mockResolvedValue(answer(204))
    await authProvider.logout({})
    expect(await authProvider.check({})).toEqual(signedOut)
  })
})

describe('authProvider signing out', () => {
  const CART = 'kipu:pos:cart:t1:c1'
  beforeEach(() => {
    localStorage.setItem(CART, '{}')
    sessionStorage.setItem('kipu:pos:active:t1', 'c1')
    api.POST.mockResolvedValue(answer(204))
  })

  it('locks the register and keeps its held sales', async () => {
    await authProvider.logout({})
    expect(publish).toHaveBeenCalledExactlyOnceWith('lock')
    expect(localStorage.getItem(CART)).toBe('{}')
  })

  it('keeps the held sales when the session expired', async () => {
    await authProvider.onError({ statusCode: 401 })
    // What Refine does with that answer.
    await authProvider.logout({ redirectPath: '/login' })
    expect(publish).toHaveBeenCalledExactlyOnceWith('lock')
    expect(localStorage.getItem(CART)).toBe('{}')
  })

  it('wipes the held sales only when asked to', async () => {
    await authProvider.logout({ wipe: true })
    expect(publish).toHaveBeenCalledExactlyOnceWith('logout')
    expect(localStorage.getItem(CART)).toBeNull()
    expect(sessionStorage.getItem('kipu:pos:active:t1')).toBeNull()
  })

  it('wipes nothing when signing out fails', async () => {
    api.POST.mockResolvedValue(answer(500))
    await authProvider.logout({ wipe: true })
    expect(publish).not.toHaveBeenCalled()
    expect(localStorage.getItem(CART)).toBe('{}')
  })
})

describe('authProvider and another business', () => {
  it('wipes what the previous one left on the device', async () => {
    localStorage.setItem('kipu:device:t1:register', 'r1')
    sessionStorage.setItem('kipu:purchase-draft:t1:u1', '{}')
    api.GET.mockResolvedValue(answer(200, { ...marta, tenant_id: 't2' }))
    await authProvider.check({})
    expect(localStorage.getItem('kipu:device:t1:register')).toBeNull()
    expect(sessionStorage.getItem('kipu:purchase-draft:t1:u1')).toBeNull()
  })
})
