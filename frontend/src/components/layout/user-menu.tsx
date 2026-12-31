import { ChevronDownIcon } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { ROLE_LABELS } from '@/lib/roles'
import type { Principal } from '@/providers/auth-provider'

/** Who is at the device, and the ways to hand it over. */
export function UserMenu({
  user,
  isLoggingOut,
  onSwitchCashier,
  onAdminLogin,
  onAuthorizeDevice,
  onLogout,
}: {
  user: Principal
  isLoggingOut: boolean
  onSwitchCashier: () => void
  onAdminLogin: () => void
  /** Null unless this role can authorize the computer and it is not yet. */
  onAuthorizeDevice: (() => void) | null
  onLogout: () => void
}) {
  const [open, setOpen] = useState(false)
  const item = (label: string, action: () => void, disabled = false) => (
    <Button
      variant="ghost"
      className="h-11 justify-start"
      disabled={disabled}
      onClick={() => {
        setOpen(false)
        action()
      }}
    >
      {label}
    </Button>
  )

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            variant="outline"
            className="h-11 min-w-0 shrink rounded-full px-3"
          />
        }
      >
        <span className="min-w-0 truncate text-xs font-semibold sm:max-w-56">
          {user.full_name}
        </span>
        <span className="text-xs font-normal text-muted-foreground">
          · {ROLE_LABELS[user.role]}
        </span>
        <ChevronDownIcon data-icon="inline-end" aria-hidden="true" />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-64 gap-0.5 p-1.5">
        {user.role !== 'warehouse' &&
          item('Cambiar cajero', onSwitchCashier)}
        {user.role !== 'owner' &&
          item('Entrar como administrador', onAdminLogin)}
        {onAuthorizeDevice &&
          item('Autorizar este equipo', onAuthorizeDevice)}
        {item(
          user.device ? 'Bloquear caja' : 'Cerrar sesión',
          onLogout,
          isLoggingOut,
        )}
      </PopoverContent>
    </Popover>
  )
}
