import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useNavigate } from 'react-router'
import { forgetSession, subscribeAuthEvents } from '@/lib/auth-sync'
import { dropRoleData, refreshIdentity } from '@/lib/session-queries'

/** Follows the sign ins, cashier switches, locks, and sign outs of other tabs. */
export function AuthSync() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  useEffect(
    () =>
      subscribeAuthEvents((type) => {
        if (type !== 'switch') {
          forgetSession(type)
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
