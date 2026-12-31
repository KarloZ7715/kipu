import { useQueryClient } from '@tanstack/react-query'
import { type ReactNode, useState } from 'react'
import { useNavigate } from 'react-router'
import { PinUnlockForm } from '@/components/auth/pin-unlock-form'
import { KipuLogo } from '@/components/brand/kipu-svgs'
import { Badge } from '@/components/ui/badge'
import { UNCONFIRMED_MOVEMENT_KEY } from '@/lib/cash'
import { readLastCashier, writeDevicePref } from '@/lib/device-storage'
import { deviceLoginErrorMessage } from '@/lib/pin-errors'
import { refreshIdentity } from '@/lib/session-queries'
import { devicePinLogin } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import type { AuthorizedDevice } from '@/providers/device-provider'

/** The lock screen of a trusted device: who is selling, and their PIN. */
export function DevicePinCard({
  device,
  notice,
  passwordLink,
  onDeviceRejected,
}: {
  device: AuthorizedDevice
  notice: ReactNode
  passwordLink: ReactNode
  /** The device stopped being trusted; its status says why. */
  onDeviceRejected: () => Promise<void>
}) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [lastCashier] = useState(() =>
    readLastCashier(device.cashiers.map((c) => c.user_id)),
  )

  const unlock = async (userId: string, pin: string) => {
    try {
      const principal = await devicePinLogin(userId, pin)
      writeDevicePref(principal.tenant_id, 'last-cashier', userId)
      const register = principal.device?.cash_register_id
      if (register) writeDevicePref(principal.tenant_id, 'register', register)
    } catch (err) {
      if (getCatalogErrorStatus(err) === 401) await onDeviceRejected()
      return deviceLoginErrorMessage(err)
    }
    sessionStorage.removeItem(UNCONFIRMED_MOVEMENT_KEY)
    // Nothing the previous user loaded may show for this one.
    queryClient.removeQueries({
      predicate: ({ queryKey }) =>
        queryKey[0] !== 'auth-device' &&
        !(queryKey[0] === 'auth' && queryKey[1] === 'check'),
    })
    await refreshIdentity(queryClient)
    await navigate('/vender', { replace: true })
    return null
  }

  return (
    <>
      <header className="flex flex-col items-center gap-2 text-center">
        <KipuLogo size={44} />
        <h1 className="line-clamp-2 text-xl font-extrabold tracking-tight text-balance break-words">
          {device.business_name}
        </h1>
        <Badge
          variant="outline"
          className="h-auto max-w-full py-1 text-center whitespace-normal"
        >
          {device.name} · Caja autorizada
        </Badge>
      </header>
      {notice}
      {device.cashiers.length === 0 ? (
        <div className="flex flex-col items-center gap-1 py-4 text-center">
          <h2 className="font-hand text-[27px] leading-[30px] font-bold text-balance text-monte">
            Todavía no hay cajeros con PIN
          </h2>
          <p className="max-w-[40ch] text-sm text-pretty text-muted-foreground">
            El propietario o un administrador puede crearlos en Negocio &gt;
            Usuarios.
          </p>
        </div>
      ) : (
        <>
          <p className="text-center text-sm text-muted-foreground">
            Elige tu nombre y escribe tu PIN.
          </p>
          <PinUnlockForm
            users={device.cashiers}
            defaultUserId={lastCashier}
            submitLabel="Entrar"
            onUnlock={unlock}
          />
        </>
      )}
      {passwordLink}
    </>
  )
}
