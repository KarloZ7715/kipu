import { useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { Link, useNavigate } from 'react-router'
import { PinUnlockForm } from '@/components/auth/pin-unlock-form'
import { LoadError } from '@/components/state-blocks'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { readDevicePref, writeDevicePref } from '@/lib/device-storage'
import { pinSwitchErrorMessage } from '@/lib/pin-errors'
import { dropRoleData, refreshIdentity } from '@/lib/session-queries'
import {
  getPinUsers,
  type Principal,
  switchCashier,
} from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'

/** Hands the device to another cashier. Mount it only while open. */
export function CashierSwitchDialog({
  user,
  onClose,
}: {
  user: Principal
  onClose: () => void
}) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { mutate: checkError } = useOnError()
  const isManager = user.role === 'owner' || user.role === 'admin'
  const { data, error, isError, refetch } = useQuery({
    queryKey: ['pin-users'],
    queryFn: getPinUsers,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  })

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const unlock = async (userId: string, pin: string) => {
    try {
      await switchCashier(userId, pin)
    } catch (err) {
      // The session itself may have expired: checking it again tells.
      if (getCatalogErrorStatus(err) === 401) void refreshIdentity(queryClient)
      return pinSwitchErrorMessage(err)
    }
    writeDevicePref(user.tenant_id, 'last-cashier', userId)
    await refreshIdentity(queryClient)
    onClose()
    await navigate('/vender')
    void dropRoleData(queryClient)
    document.getElementById('main-content')?.focus()
    return null
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Cambiar cajero</DialogTitle>
          <DialogDescription>
            Elige tu nombre y escribe tu PIN.
          </DialogDescription>
        </DialogHeader>
        {isError && !data ? (
          <LoadError
            compact
            title="No pudimos cargar los cajeros"
            onRetry={() => void refetch()}
          />
        ) : !data ? (
          <Skeleton className="h-64 w-full" aria-busy="true" />
        ) : data.length === 0 ? (
          <p className="text-sm">
            {isManager ? (
              <>
                Todavía no hay cajeros con PIN.{' '}
                <Link
                  to="/negocio/usuarios"
                  onClick={onClose}
                  className="font-semibold text-monte underline underline-offset-3"
                >
                  Configurar cajeros
                </Link>
              </>
            ) : (
              'Pide a un administrador que configure los cajeros.'
            )}
          </p>
        ) : (
          <PinUnlockForm
            users={data}
            defaultUserId={readDevicePref(user.tenant_id, 'last-cashier')}
            submitLabel="Entrar"
            onUnlock={unlock}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
