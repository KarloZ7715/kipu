import { useLogout } from '@refinedev/core'
import { useQueryClient } from '@tanstack/react-query'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { clearAllDrafts } from '@/lib/purchase-draft'
import type { LogoutParams } from '@/providers/auth-provider'

const FAILED = 'No pudimos cerrar la sesión. Intenta de nuevo.'

/**
 * Signs out. By default it locks the register and keeps its held sales and
 * purchase drafts; `wipe` removes them too.
 */
export function useEndSession() {
  const { mutate: logout, isPending } = useLogout<LogoutParams>({
    mutationOptions: { networkMode: 'always' },
  })
  const queryClient = useQueryClient()
  const { showError } = useKipuToast()

  const endSession = ({ wipe = false }: LogoutParams = {}) => {
    logout(
      { wipe },
      {
        onSuccess: (result) => {
          if (result.success) {
            if (wipe) clearAllDrafts()
            queryClient.clear()
            return
          }
          showError(result.error?.message || FAILED)
        },
        onError: () => showError(FAILED),
      },
    )
  }

  return { endSession, isPending }
}
