import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useNavigate } from 'react-router'
import { subscribeAuthEvents } from '@/lib/auth-sync'
import { forgetPrincipal } from '@/lib/principal-cache'
import { clearAllDrafts } from '@/lib/purchase-draft'
import { dropRoleData, refreshIdentity } from '@/lib/session-queries'

/** Follows the sign ins, cashier switches, and sign outs of other tabs. */
export function AuthSync() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  useEffect(
    () =>
      subscribeAuthEvents((type) => {
        if (type === 'logout') {
          forgetPrincipal()
          clearAllDrafts()
          queryClient.clear()
          void navigate('/login', { replace: true })
          return
        }
        void refreshIdentity(queryClient).then(() => dropRoleData(queryClient))
      }),
    [queryClient, navigate],
  )

  return null
}
