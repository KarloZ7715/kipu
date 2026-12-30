import type { QueryClient } from '@tanstack/react-query'

// Refine keeps identity, permissions, and the session check under ['auth'].

/** Refetches who is signed in, keeping the old answer on screen meanwhile. */
export function refreshIdentity(queryClient: QueryClient): Promise<void> {
  return queryClient.invalidateQueries({ queryKey: ['auth'] })
}

/** Drops what the previous user's role loaded, and refetches what is on screen. */
export function dropRoleData(queryClient: QueryClient): Promise<void> {
  return queryClient.resetQueries({
    predicate: (query) => query.queryKey[0] !== 'auth',
  })
}
