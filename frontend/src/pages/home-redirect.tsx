import { useGetIdentity } from '@refinedev/core'
import { Navigate } from 'react-router'
import { homePath } from '@/lib/nav'
import type { Principal } from '@/providers/auth-provider'

/** Sends each role to where its day starts. */
export function HomeRedirect() {
  const { data: user } = useGetIdentity<Principal>()
  if (!user) return null
  return <Navigate to={homePath(user.role)} replace />
}
