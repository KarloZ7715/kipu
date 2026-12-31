// The last identity the API confirmed, so that reloading without a connection
// does not look like being signed out. It holds nothing secret: the session
// itself stays in an HTTP-only cookie.
import type { components } from '@/api/schema'

type Principal = components['schemas']['PrincipalBody']

const KEY = 'kipu:principal'

export function rememberPrincipal(principal: Principal): void {
  const { user_id, tenant_id, full_name, role, enabled_modules, device } =
    principal
  const value = JSON.stringify({
    user_id,
    tenant_id,
    full_name,
    role,
    enabled_modules,
    device,
  })
  for (const open of [() => localStorage, () => sessionStorage]) {
    try {
      open().setItem(KEY, value)
    } catch {
      // The other storage may still work.
    }
  }
}

export function readCachedPrincipal(): Principal | null {
  // localStorage is shared by every tab, so it wins: a sign out elsewhere must
  // not be undone by this tab's copy. That copy only covers a blocked storage.
  for (const open of [() => localStorage, () => sessionStorage]) {
    try {
      const parsed = JSON.parse(
        open().getItem(KEY) ?? 'null',
      ) as Principal | null
      return parsed?.user_id && parsed.tenant_id && parsed.role
        ? // Copies saved before trusted devices existed carry none.
          { ...parsed, device: parsed.device ?? null }
        : null
    } catch {
      // Try the next storage.
    }
  }
  return null
}

export function forgetPrincipal(): void {
  for (const open of [() => localStorage, () => sessionStorage]) {
    try {
      open().removeItem(KEY)
    } catch {
      // Nothing to forget without storage.
    }
  }
}
