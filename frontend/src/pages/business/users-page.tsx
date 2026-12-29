import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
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
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { AccessLinkDialog } from '@/components/users/access-link-dialog'
import { SupervisorPinDialog } from '@/components/users/supervisor-pin-dialog'
import { UserDialog } from '@/components/users/user-dialog'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { ROLE_LABELS } from '@/lib/roles'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  type User,
  type UserAccess,
  getUsers,
  mapUserError,
  renewUserAccess,
  updateUser,
} from '@/providers/users-provider'

function UserItem({
  user,
  isSelf,
  canManage,
  isBusy,
  onEdit,
  onSetPin,
  onSetActive,
  onRenew,
}: {
  user: User
  isSelf: boolean
  canManage: boolean
  isBusy: boolean
  onEdit: () => void
  onSetPin: () => void
  onSetActive: (active: boolean) => void
  onRenew: () => void
}) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-4 gap-y-3 border-b border-border px-5 py-4 last:border-b-0">
      <div className="min-w-0 flex-1 basis-56">
        <p className="flex flex-wrap items-center gap-2 text-sm font-semibold break-words text-foreground">
          {user.full_name}
          {isSelf && (
            <span className="font-normal text-muted-foreground">(tú)</span>
          )}
          {!user.is_active ? (
            <Badge variant="outline">Inactivo</Badge>
          ) : (
            user.awaiting_password && (
              <Badge variant="secondary">Falta crear contraseña</Badge>
            )
          )}
        </p>
        <p className="text-sm break-all text-muted-foreground">
          {ROLE_LABELS[user.role]} ·{' '}
          {user.email ?? (user.has_pin ? 'Entra con PIN' : 'Sin PIN')}
        </p>
      </div>
      {canManage && (
        <div className="flex flex-wrap gap-2">
          {user.is_active && user.awaiting_password && !isSelf && (
            <Button
              variant="outline"
              size="sm"
              disabled={isBusy}
              onClick={onRenew}
              aria-label={`Crear enlace nuevo para ${user.full_name}`}
            >
              Enlace nuevo
            </Button>
          )}
          <Button
            variant="outline"
            size="sm"
            disabled={isBusy}
            onClick={onEdit}
            aria-label={`Editar a ${user.full_name}`}
          >
            Editar
          </Button>
          {isSelf && (user.role === 'owner' || user.role === 'admin') && (
            <Button
              variant="outline"
              size="sm"
              disabled={isBusy}
              onClick={onSetPin}
            >
              {user.has_pin
                ? 'Cambiar PIN de supervisor'
                : 'Crear PIN de supervisor'}
            </Button>
          )}
          {!isSelf && (
            <Button
              variant="ghost"
              size="sm"
              disabled={isBusy}
              onClick={() => onSetActive(!user.is_active)}
              aria-label={`${user.is_active ? 'Desactivar' : 'Reactivar'} a ${user.full_name}`}
            >
              {user.is_active ? 'Desactivar' : 'Reactivar'}
            </Button>
          )}
        </div>
      )}
    </li>
  )
}

export function UsersPage() {
  const { data: me } = useGetIdentity<Principal>()
  const isOwner = me?.role === 'owner'
  const canView = isOwner || me?.role === 'admin'
  const queryClient = useQueryClient()
  const { showSuccess, showError } = useKipuToast()
  const { mutate: checkError } = useOnError()

  // undefined closed, null creating, or the user being changed.
  const [editing, setEditing] = useState<User | null>()
  const [settingPin, setSettingPin] = useState<User | null>(null)
  const [deactivating, setDeactivating] = useState<User | null>(null)
  const [link, setLink] = useState<{ name: string; access: UserAccess }>()
  const [busyId, setBusyId] = useState<string | null>(null)

  const queryKey = ['users', me?.user_id]
  const { data, error, isError, refetch } = useQuery({
    queryKey,
    queryFn: getUsers,
    // A null identity means the session expired: the request then fails with
    // 401 and leads to the login page instead of loading forever.
    enabled: canView || me === null,
    retry: (count, err) => getCatalogErrorStatus(err) !== 401 && count < 3,
  })

  // Redirects to the login page when the session expired.
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  useEffect(() => {
    const previousTitle = document.title
    document.title = 'Usuarios · Kipu'
    return () => {
      document.title = previousTitle
    }
  }, [])

  const refresh = () => queryClient.invalidateQueries({ queryKey })

  const run = async (user: User, action: () => Promise<void>) => {
    setBusyId(user.id)
    try {
      await action()
    } catch (err) {
      checkError(err)
      showError(mapUserError(err).message ?? 'No pudimos guardar el cambio.')
    } finally {
      setBusyId(null)
      // Also after an error, because another person may have changed the list.
      void refresh()
    }
  }

  const setActive = (user: User, isActive: boolean) =>
    run(user, async () => {
      await updateUser(user.id, { is_active: isActive })
      showSuccess(
        isActive
          ? `${user.full_name} puede entrar de nuevo`
          : `${user.full_name} ya no puede entrar`,
      )
    })

  const renew = (user: User) =>
    run(user, async () => {
      const { access } = await renewUserAccess(user.id)
      if (access) setLink({ name: user.full_name, access })
    })

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-extrabold tracking-tight text-foreground">
            Usuarios
          </h1>
          <p className="text-sm text-muted-foreground">
            Las personas que entran a Kipu en tu negocio.
          </p>
        </div>
        {data && (
          <Button onClick={() => setEditing(null)}>Agregar usuario</Button>
        )}
      </div>

      {me && !canView ? (
        <div className="rounded-xl border border-border bg-card">
          <RestrictedAccess
            as="h2"
            back={false}
            title="Sin acceso a usuarios"
          >
            Solo el propietario y los administradores pueden ver los usuarios.
          </RestrictedAccess>
        </div>
      ) : isError && !data ? (
        <div className="rounded-xl border border-border bg-card">
          <LoadError
            title="No pudimos cargar los usuarios"
            onRetry={() => refetch()}
          />
        </div>
      ) : !data ? (
        <Skeleton className="h-56 w-full rounded-xl" aria-busy="true" />
      ) : (
        <>
          {data.admin_limit !== null && (
            <p className="rounded-xl border border-border bg-paper-note px-5 py-4 text-sm text-foreground">
              Usas {data.admin_count} de {data.admin_limit} usuarios activos que
              no son cajeros. Puedes tener todos los cajeros que necesites.
            </p>
          )}
          <ul className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
            {data.items.map((user) => (
              <UserItem
                key={user.id}
                user={user}
                isSelf={user.id === me?.user_id}
                canManage={isOwner || user.role !== 'owner'}
                isBusy={busyId === user.id}
                onEdit={() => setEditing(user)}
                onSetPin={() => setSettingPin(user)}
                onSetActive={(active) =>
                  active ? void setActive(user, true) : setDeactivating(user)
                }
                onRenew={() => void renew(user)}
              />
            ))}
          </ul>
        </>
      )}

      {editing !== undefined && (
        <UserDialog
          user={editing}
          canManageOwners={isOwner}
          onClose={() => setEditing(undefined)}
          onSaved={(user, access) => {
            setEditing(undefined)
            void refresh()
            if (user.id === me?.user_id) {
              // The name and role in the header come from the session.
              void queryClient.invalidateQueries({ queryKey: ['auth'] })
            }
            if (access) {
              setLink({ name: user.full_name, access })
            } else {
              showSuccess('Usuario guardado')
            }
          }}
        />
      )}

      {settingPin && (
        <SupervisorPinDialog
          user={settingPin}
          onClose={() => setSettingPin(null)}
          onSaved={() => {
            setSettingPin(null)
            void refresh()
            showSuccess('PIN de supervisor guardado')
          }}
        />
      )}

      {link && (
        <AccessLinkDialog
          name={link.name}
          access={link.access}
          onClose={() => setLink(undefined)}
        />
      )}

      <AlertDialog
        open={deactivating !== null}
        onOpenChange={(open) => {
          if (!open) setDeactivating(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              ¿Desactivar a {deactivating?.full_name}?
            </AlertDialogTitle>
            <AlertDialogDescription>
              Se cierra su sesión y no podrá entrar. Sus ventas y movimientos se
              conservan, y puedes reactivar a esta persona cuando quieras.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancelar</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (deactivating) void setActive(deactivating, false)
                setDeactivating(null)
              }}
            >
              Desactivar
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
