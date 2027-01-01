import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'
import { EmptyDevicesIllustration } from '@/components/brand/devices-illustrations'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { AuthorizeDeviceDialog } from '@/components/devices/authorize-device-dialog'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { useEndSession } from '@/hooks/use-end-session'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { publishAuthEvent } from '@/lib/auth-sync'
import { formatDateTime } from '@/lib/cash'
import { writeDevicePref } from '@/lib/device-storage'
import { refreshIdentity } from '@/lib/session-queries'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  type Device,
  getDevices,
  revokeDevice,
} from '@/providers/device-provider'

const ACTION = 'h-11 sm:h-9 pointer-coarse:h-11'

function DeviceRow({
  device,
  isBusy,
  onRevoke,
}: {
  device: Device
  isBusy: boolean
  onRevoke: () => void
}) {
  const action = device.is_current ? 'Desautorizar' : 'Revocar'
  return (
    <li className="flex flex-col gap-3 rounded-xl border border-border bg-card px-4 py-4 sm:flex-row sm:items-center sm:justify-between sm:rounded-none sm:border-0 sm:border-b sm:px-5 sm:last:border-b-0">
      <div className="min-w-0">
        <p className="flex flex-wrap items-center gap-2 text-sm font-semibold break-words">
          {device.name}
          {device.is_current && <Badge>Este equipo</Badge>}
          {device.status === 'expired' && (
            <Badge className="border-maiz bg-paper-note text-maiz-ink">
              Vencido
            </Badge>
          )}
        </p>
        <p className="text-sm text-muted-foreground tabular-nums">
          {device.cash_register?.code ?? 'Sin caja asociada'} ·{' '}
          {device.last_used_at
            ? `Último uso: ${formatDateTime(device.last_used_at)}`
            : 'Sin usar todavía'}
        </p>
      </div>
      <Button
        variant="outline"
        className={
          device.is_current
            ? `${ACTION} shrink-0`
            : `${ACTION} shrink-0 border-destructive/40 text-destructive hover:bg-destructive/10 hover:text-destructive`
        }
        disabled={isBusy}
        onClick={onRevoke}
        aria-label={`${action} ${device.name}`}
      >
        {action}
      </Button>
    </li>
  )
}

function RevokedDevices({ devices }: { devices: Device[] }) {
  return (
    <Collapsible>
      <CollapsibleTrigger className="group flex min-h-11 items-center gap-2 rounded-md text-sm font-semibold text-muted-foreground tabular-nums hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none">
        <ChevronDownIcon
          aria-hidden="true"
          className="size-4 -rotate-90 transition-transform group-data-panel-open:rotate-0"
        />
        Equipos revocados ({devices.length})
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul className="mt-1 overflow-hidden rounded-xl border border-border bg-card">
          {devices.map((device) => (
            <li
              key={device.id}
              className="border-b border-border px-4 py-3 last:border-b-0 sm:px-5"
            >
              <p className="text-sm font-semibold break-words">{device.name}</p>
              {device.revoked_at && (
                <p className="text-sm text-muted-foreground tabular-nums">
                  Revocado: {formatDateTime(device.revoked_at)}
                  {device.revoked_by_name && ` · ${device.revoked_by_name}`}
                </p>
              )}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  )
}

/** Shown once this browser is trusted: the register should be locked next. */
function AuthorizedDialog({
  isLocking,
  onLock,
  onClose,
}: {
  isLocking: boolean
  onLock: () => void
  onClose: () => void
}) {
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Este equipo quedó autorizado</DialogTitle>
          <DialogDescription>
            Tu sesión sigue abierta. Bloquea la caja antes de dejársela a un
            cajero.
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" className="h-11" onClick={onClose}>
            Seguir aquí
          </Button>
          <Button className="h-11" disabled={isLocking} onClick={onLock}>
            Bloquear caja
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function DevicesPage() {
  const { data: me } = useGetIdentity<Principal>()
  const canView = me?.role === 'owner' || me?.role === 'admin'
  const queryClient = useQueryClient()
  const { showSuccess, showError } = useKipuToast()
  const { mutate: checkError } = useOnError()
  const { endSession, isPending: isLocking } = useEndSession()
  const [searchParams, setSearchParams] = useSearchParams()

  const [dialog, setDialog] = useState<'authorize' | 'authorized' | null>(null)
  const [revoking, setRevoking] = useState<Device | null>(null)
  // Kept while the dialog fades out, so its text does not change.
  const [shown, setShown] = useState<Device | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)

  const queryKey = ['devices', me?.user_id]
  const { data, error, isError, refetch } = useQuery({
    queryKey,
    queryFn: getDevices,
    // A null identity means the session expired: the request then fails with
    // 401 and leads to the login page instead of loading forever.
    enabled: canView || me === null,
    retry: (count, err) => getCatalogErrorStatus(err) !== 401 && count < 3,
  })

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  useEffect(() => {
    const previousTitle = document.title
    document.title = 'Equipos · Kipu'
    return () => {
      document.title = previousTitle
    }
  }, [])

  const listed = data?.filter((d) => d.status !== 'revoked') ?? []
  const revoked = data?.filter((d) => d.status === 'revoked') ?? []
  const authorizedHere = listed.some(
    (d) => d.is_current && d.status === 'active',
  )

  // The user menu links here to authorize the computer.
  const wantsToAuthorize = searchParams.get('autorizar') === '1'
  const authorizing =
    dialog === 'authorize' ||
    (dialog === null && wantsToAuthorize && !authorizedHere)
  const forgetRequest = () => {
    if (wantsToAuthorize) setSearchParams({}, { replace: true })
  }
  // Nothing to authorize: deauthorizing later must not open the dialog.
  useEffect(() => {
    if (wantsToAuthorize && authorizedHere) {
      setSearchParams({}, { replace: true })
    }
  }, [wantsToAuthorize, authorizedHere, setSearchParams])

  const refresh = () => queryClient.invalidateQueries({ queryKey })

  /** The session is now bound to another device, or to none. */
  const followSession = async () => {
    await refreshIdentity(queryClient)
    publishAuthEvent('switch')
  }

  const authorized = async (device: Device) => {
    if (me && device.cash_register) {
      writeDevicePref(me.tenant_id, 'register', device.cash_register.id)
    }
    await followSession()
    forgetRequest()
    setDialog('authorized')
    void refresh()
  }

  const revoke = async (device: Device) => {
    setRevoking(null)
    setBusyId(device.id)
    try {
      await revokeDevice(device.id)
      if (device.is_current) await followSession()
      showSuccess(
        device.is_current
          ? 'Este equipo ya no está autorizado'
          : `${device.name} quedó revocado`,
      )
    } catch (err) {
      checkError(err)
      showError(
        getCatalogErrorStatus(err) === 404
          ? 'Este equipo ya no existe.'
          : 'No pudimos revocar el equipo. Intenta de nuevo.',
      )
    } finally {
      setBusyId(null)
      // Also after an error, because another person may have changed the list.
      void refresh()
    }
  }

  const authorizeButton = (
    <Button className="h-11 sm:h-9" onClick={() => setDialog('authorize')}>
      Autorizar este equipo
    </Button>
  )

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2.5">
            <h1 className="text-xl font-extrabold tracking-tight">Equipos</h1>
            <HelpNotePopover title="¿Hasta cuándo sirve?" size="medium">
              El equipo sigue autorizado mientras se use al menos cada 90 días.
              Si se pierde, revócalo aquí.
            </HelpNotePopover>
          </div>
          <p className="text-sm text-muted-foreground">
            Equipos donde tus cajeros entran con PIN.
          </p>
        </div>
        {data && listed.length > 0 && !authorizedHere && authorizeButton}
      </div>

      {me && !canView ? (
        <div className="rounded-xl border border-border bg-card">
          <RestrictedAccess as="h2" back={false} title="Sin acceso a equipos">
            Solo el propietario y los administradores pueden ver los equipos.
          </RestrictedAccess>
        </div>
      ) : isError && !data ? (
        <div className="rounded-xl border border-border bg-card">
          <LoadError
            title="No pudimos cargar los equipos"
            onRetry={() => void refetch()}
          />
        </div>
      ) : !data ? (
        <Skeleton className="h-56 w-full rounded-xl" aria-busy="true" />
      ) : (
        <>
          {listed.length === 0 ? (
            <div className="kx-blank rounded-xl border border-border bg-card">
              <EmptyDevicesIllustration />
              <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
                Aún no hay equipos autorizados
              </h2>
              <p className="mt-1 mb-4 max-w-[42ch] text-sm text-muted-foreground">
                Autoriza el computador del mostrador para que tus cajeros entren
                con PIN.
              </p>
              {authorizeButton}
            </div>
          ) : (
            <ul className="flex flex-col gap-2 sm:gap-0 sm:overflow-hidden sm:rounded-xl sm:border sm:border-border sm:bg-card sm:shadow-2xs">
              {listed.map((device) => (
                <DeviceRow
                  key={device.id}
                  device={device}
                  isBusy={busyId === device.id}
                  onRevoke={() => {
                    setShown(device)
                    setRevoking(device)
                  }}
                />
              ))}
            </ul>
          )}
          {revoked.length > 0 && <RevokedDevices devices={revoked} />}
        </>
      )}

      {authorizing && data && (
        <AuthorizeDeviceDialog
          devices={data}
          onClose={() => {
            forgetRequest()
            setDialog(null)
          }}
          onAuthorized={authorized}
          onStale={() => void refresh()}
        />
      )}
      {dialog === 'authorized' && (
        <AuthorizedDialog
          isLocking={isLocking}
          onLock={() => endSession()}
          onClose={() => setDialog(null)}
        />
      )}

      <AlertDialog
        open={revoking !== null}
        onOpenChange={(open) => {
          if (!open) setRevoking(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {shown?.is_current
                ? '¿Desautorizar este equipo?'
                : `¿Revocar ${shown?.name}?`}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {shown?.is_current
                ? 'Tus cajeros ya no podrán entrar aquí con PIN. Tu sesión sigue abierta.'
                : 'Se cierran sus sesiones activas y nadie podrá entrar ahí con PIN.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel className="h-11 sm:h-9">
              Cancelar
            </AlertDialogCancel>
            <AlertDialogAction
              className={
                shown?.is_current
                  ? 'h-11 sm:h-9'
                  : 'h-11 bg-destructive text-destructive-foreground hover:bg-destructive/90 sm:h-9'
              }
              onClick={() => {
                if (revoking) void revoke(revoking)
              }}
            >
              {shown?.is_current ? 'Desautorizar' : 'Revocar'}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
