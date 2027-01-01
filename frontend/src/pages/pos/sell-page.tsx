import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { WifiOffIcon } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import {
  EmptyShiftsIllustration,
  NoRegisterIllustration,
} from '@/components/brand/cash-illustrations'
import { OpenShiftForm } from '@/components/cash/open-shift-form'
import { PosWorkspace } from '@/components/pos/pos-workspace'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useOnlineStatus } from '@/hooks/use-online-status'
import { readDevicePref, writeDevicePref } from '@/lib/device-storage'
import { resolveShiftGate } from '@/lib/shift-gate'
import type { Principal } from '@/providers/auth-provider'
import { type CashRegister, getCashRegisters } from '@/providers/cash-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'

const HEADING =
  'mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte'

export function SellPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Vender · Kipu'
  }, [])

  if (user?.role === 'warehouse') {
    return (
      <RestrictedAccess title="Sin acceso al punto de venta">
        Tu rol no vende. Pídele al propietario o a un administrador lo que
        necesites.
      </RestrictedAccess>
    )
  }

  return user ? (
    <ShiftGate user={user} />
  ) : (
    <Frame>
      <Skeleton className="h-48 w-full rounded-xl" aria-busy="true" />
    </Frame>
  )
}

function Frame({ children }: { children: ReactNode }) {
  const online = useOnlineStatus()
  return (
    <div className="mx-auto flex w-full max-w-[1240px] flex-col gap-4 px-3 py-4 sm:px-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-extrabold tracking-tight">Vender</h1>
        {!online && (
          <p
            role="status"
            className="inline-flex items-center gap-1.5 rounded-full bg-muted px-3 py-1 text-xs font-medium text-muted-foreground"
          >
            <WifiOffIcon className="size-3.5" aria-hidden="true" />
            Sin conexión
          </p>
        )}
      </div>
      {children}
    </div>
  )
}

function ShiftGate({ user }: { user: Principal }) {
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const queryClient = useQueryClient()
  const [savedId, setSavedId] = useState(() =>
    readDevicePref(user.tenant_id, 'register'),
  )
  const [changing, setChanging] = useState(false)
  const [openingId, setOpeningId] = useState<string | null>(null)

  const { data, error, isError, refetch } = useQuery({
    queryKey: ['cash-registers'],
    queryFn: getCashRegisters,
    networkMode: 'always',
    retry: (count, err) => getCatalogErrorStatus(err) === undefined && count < 2,
  })

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const choose = (registerId: string) => {
    writeDevicePref(user.tenant_id, 'register', registerId)
    setSavedId(registerId)
    setChanging(false)
  }
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['cash-registers'] })
    void queryClient.invalidateQueries({ queryKey: ['cash-sessions'] })
  }

  if (isError && !data) {
    return (
      <Frame>
        <LoadError
          title="No pudimos cargar las cajas"
          onRetry={() => void refetch()}
        />
      </Frame>
    )
  }
  if (!data) {
    return (
      <Frame>
        <Skeleton className="h-48 w-full rounded-xl" aria-busy="true" />
      </Frame>
    )
  }

  const gate = resolveShiftGate(
    data,
    savedId,
    user.device?.cash_register_id ?? null,
  )

  if (gate.kind === 'no-register') {
    return (
      <Frame>
      <Blank>
        <NoRegisterIllustration />
        <h2 className={HEADING}>Tu negocio no tiene cajas activas</h2>
        <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
          {user.role === 'cashier'
            ? 'Pide a un administrador que configure una caja para vender.'
            : 'Este negocio no tiene cajas activas. Contacta a soporte o configura una caja desde la administración.'}
        </p>
      </Blank>
      </Frame>
    )
  }

  const changeable = 'open' in gate && gate.open.length > 1
  if (gate.kind === 'closed' || (gate.kind === 'linked-closed' && !changing)) {
    const choices = gate.kind === 'closed' ? gate.registers : gate.closed
    const preferred =
      gate.kind === 'closed' ? (gate.linkedId ?? savedId) : gate.register.id
    const register =
      choices.find((r) => r.id === (openingId ?? preferred)) ?? choices[0]
    return (
      <Frame>
      <Blank>
        <EmptyShiftsIllustration />
        <h2 className={HEADING}>Abre el turno para vender</h2>
        {gate.kind === 'linked-closed' && (
          <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
            {describeOtherShifts(gate.open, gate.register)}
          </p>
        )}
        <div className="mt-4 flex w-full max-w-sm flex-col gap-4 text-left">
          {choices.length > 1 && (
            <RegisterPicker
              legend="Caja"
              registers={choices}
              selectedId={register.id}
              onSelect={setOpeningId}
            />
          )}
          <OpenShiftForm
            key={register.id}
            register={register}
            onStale={refresh}
            onOpened={() => {
              choose(register.id)
              showSuccess(`${register.name} abierta`)
              refresh()
            }}
          />
          {gate.kind === 'linked-closed' && (
            <Button
              type="button"
              variant="outline"
              className="h-11 self-start"
              onClick={() =>
                gate.open.length === 1
                  ? choose(gate.open[0].id)
                  : setChanging(true)
              }
            >
              Usar otra caja abierta
            </Button>
          )}
        </div>
      </Blank>
      </Frame>
    )
  }

  if (
    gate.kind === 'choose' ||
    gate.kind === 'linked-closed' ||
    (changing && changeable)
  ) {
    return (
      <Frame>
      <div className="mx-auto w-full max-w-sm rounded-xl border border-border bg-card p-5 shadow-2xs">
        <RegisterPicker
          legend="¿Qué caja usa este equipo?"
          registers={gate.open}
          selectedId={gate.kind === 'ready' ? gate.register.id : null}
          onSelect={choose}
        />
      </div>
      </Frame>
    )
  }

  return (
    <PosWorkspace
      // A cart belongs to the device; its session is whatever is open now.
      key={gate.register.id}
      user={user}
      register={gate.register.name}
      sessionId={gate.register.open_session!.id}
      onChangeRegister={changeable ? () => setChanging(true) : null}
    />
  )
}

const listCodes = new Intl.ListFormat('es-CO', { type: 'conjunction' })

/** Why the shift of another register is not the one offered. */
function describeOtherShifts(open: CashRegister[], linked: CashRegister) {
  const codes = listCodes.format(open.map((r) => r.code))
  const are = open.length > 1 ? 'están abiertas' : 'está abierta'
  return `${codes} ${are}, pero este equipo usa ${linked.code}.`
}

function Blank({ children }: { children: ReactNode }) {
  return (
    <div className="kx-blank rounded-xl border border-border bg-card">
      {children}
    </div>
  )
}

function RegisterPicker({
  legend,
  registers,
  selectedId,
  onSelect,
}: {
  legend: string
  registers: CashRegister[]
  selectedId: string | null
  onSelect: (registerId: string) => void
}) {
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 text-sm font-bold">{legend}</legend>
      {registers.map((register) => (
        <Button
          key={register.id}
          type="button"
          variant="outline"
          aria-pressed={register.id === selectedId}
          onClick={() => onSelect(register.id)}
          className="h-auto min-h-12 justify-start py-2 text-left whitespace-normal aria-pressed:border-monte aria-pressed:bg-monte-tint aria-pressed:text-monte"
        >
          {register.name} · {register.location_name}
        </Button>
      ))}
    </fieldset>
  )
}
