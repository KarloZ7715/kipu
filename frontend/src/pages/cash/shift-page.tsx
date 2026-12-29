import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { CashMovementDialog } from '@/components/cash/cash-movement-dialog'
import { CloseSessionDialog } from '@/components/cash/close-session-dialog'
import { MoneyField } from '@/components/cash/money-field'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { formatDateTime } from '@/lib/cash'
import { parseCopInputToCents } from '@/lib/money'
import type { Role } from '@/lib/roles'
import { isUnconfirmed } from '@/lib/write-errors'
import type { Principal } from '@/providers/auth-provider'
import {
  type CashRegister,
  cashErrorMessage,
  getCashRegisters,
  openCashSession,
} from '@/providers/cash-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'

export function CashForbidden() {
  return (
    <RestrictedAccess title="Sin acceso a la caja">
      Tu rol no maneja la caja. Pídele al propietario o a un administrador lo
      que necesites.
    </RestrictedAccess>
  )
}

function OpenShiftForm({
  register,
  onOpened,
  onStale,
}: {
  register: CashRegister
  onOpened: () => void
  onStale: () => void
}) {
  const { mutate: checkError } = useOnError()
  const [opening, setOpening] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const cents = parseCopInputToCents(opening)

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setError(null)
    if (cents === null) {
      inputRef.current?.focus()
      return
    }
    setPending(true)
    try {
      await openCashSession(register.id, cents)
      onOpened()
    } catch (err) {
      checkError(err)
      setError(
        isUnconfirmed(err)
          ? 'No sabemos si el turno quedó abierto. Revisa tu conexión e intenta de nuevo.'
          : cashErrorMessage(err),
      )
      // It may be open already, by this attempt or by someone else.
      onStale()
    } finally {
      setPending(false)
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      noValidate
      className="flex max-w-sm flex-col gap-4"
    >
      <MoneyField
        label="Base inicial"
        ref={inputRef}
        value={opening}
        onChange={setOpening}
        disabled={pending}
        help="El efectivo con el que arranca la caja. No se puede cambiar después."
        error={
          submitted && cents === null
            ? 'Escribe la base, o 0 si la caja arranca vacía.'
            : undefined
        }
      />
      {error && <FieldError>{error}</FieldError>}
      <Button type="submit" className="self-start" disabled={pending}>
        {pending && <Spinner data-icon="inline-start" />}
        Abrir turno
      </Button>
    </form>
  )
}

type OpenDialog = {
  kind: 'in' | 'out' | 'close'
  sessionId: string
  registerName: string
  /** Taken when opening: during an outage the identity becomes null, and the
   * dialog must stay with the ID of the operation to retry. */
  role: Role
}

export function ShiftPage() {
  const { data: user } = useGetIdentity<Principal>()
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const queryClient = useQueryClient()
  const [dialog, setDialog] = useState<OpenDialog | null>(null)
  const isManager = user?.role === 'owner' || user?.role === 'admin'
  const allowed = isManager || user?.role === 'cashier'

  const { data, error, isError, refetch } = useQuery({
    queryKey: ['cash-registers'],
    queryFn: getCashRegisters,
    // A null identity means the session expired: the request then fails with
    // 401 and leads to the login page.
    enabled: allowed || user === null,
    retry: (count, err) => getCatalogErrorStatus(err) === undefined && count < 2,
  })

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])
  useEffect(() => {
    document.title = 'Turno de caja · Kipu'
  }, [])

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['cash-registers'] })
    void queryClient.invalidateQueries({ queryKey: ['cash-sessions'] })
    void queryClient.invalidateQueries({ queryKey: ['cash-session'] })
  }

  if (user && !allowed) return <CashForbidden />

  const registers = data?.filter(
    (register) => register.is_active || register.open_session,
  )

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <div>
        <h1 className="text-xl font-extrabold tracking-tight">Turno de caja</h1>
        <p className="text-sm text-muted-foreground">
          Abre la caja para vender y ciérrala al terminar.
        </p>
      </div>

      {isError && !data ? (
        <LoadError
          title="No pudimos cargar las cajas"
          onRetry={() => void refetch()}
        />
      ) : !registers ? (
        <Skeleton className="h-48 w-full rounded-xl" aria-busy="true" />
      ) : registers.length === 0 ? (
        <p className="rounded-xl border border-border bg-card px-5 py-10 text-center text-sm text-muted-foreground">
          Tu negocio no tiene cajas activas.
        </p>
      ) : (
        registers.map((register) => {
          const session = register.open_session
          const open = (kind: OpenDialog['kind']) =>
            session &&
            user &&
            setDialog({
              kind,
              role: user.role,
              sessionId: session.id,
              registerName: register.name,
            })
          return (
            <section
              key={register.id}
              aria-labelledby={`register-${register.id}`}
              className="flex flex-col gap-4 rounded-xl border border-border bg-card p-5 shadow-2xs"
            >
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <h2
                    id={`register-${register.id}`}
                    className="text-base font-bold break-words"
                  >
                    {register.name}
                  </h2>
                  {session ? (
                    <Badge>Turno abierto</Badge>
                  ) : (
                    <Badge variant="outline">Cerrada</Badge>
                  )}
                </div>
                <p className="text-sm text-muted-foreground">
                  {session
                    ? `${session.opened_by_name} la abrió el ${formatDateTime(session.opened_at)}`
                    : register.location_name}
                </p>
              </div>

              {session ? (
                <div className="flex flex-wrap gap-2">
                  <Button onClick={() => open('close')}>Cerrar turno</Button>
                  <Button variant="outline" onClick={() => open('in')}>
                    Entrada
                  </Button>
                  <Button variant="outline" onClick={() => open('out')}>
                    Retiro
                  </Button>
                  {isManager && (
                    <Button
                      variant="ghost"
                      nativeButton={false}
                      render={<Link to={`/caja/turnos/${session.id}`} />}
                    >
                      Ver cómo va
                    </Button>
                  )}
                </div>
              ) : (
                <OpenShiftForm
                  register={register}
                  onStale={refresh}
                  onOpened={() => {
                    showSuccess(`${register.name} abierta`)
                    refresh()
                  }}
                />
              )}
            </section>
          )
        })
      )}

      {dialog?.kind === 'close' && (
        <CloseSessionDialog
          sessionId={dialog.sessionId}
          registerName={dialog.registerName}
          canSeeReport={dialog.role !== 'cashier'}
          onClosed={refresh}
          onClose={() => {
            setDialog(null)
            refresh()
          }}
        />
      )}
      {dialog && dialog.kind !== 'close' && (
        <CashMovementDialog
          kind={dialog.kind}
          sessionId={dialog.sessionId}
          role={dialog.role}
          onClose={() => setDialog(null)}
          onSaved={(message) => {
            setDialog(null)
            showSuccess(message)
            refresh()
          }}
        />
      )}
    </div>
  )
}
