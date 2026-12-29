import { useGetIdentity } from '@refinedev/core'
import { Navigate } from 'react-router'
import type { Principal } from '@/providers/auth-provider'

/** The first page of Negocio the role can open: only owners see the profile. */
export function NegocioRedirect() {
  const { data: user } = useGetIdentity<Principal>()
  if (!user) return null
  return (
    <Navigate
      to={user.role === 'owner' ? '/negocio/fiscal' : '/negocio/usuarios'}
      replace
    />
  )
}
