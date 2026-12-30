import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ GET: vi.fn(), POST: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api, API_URL: '/api' }))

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
