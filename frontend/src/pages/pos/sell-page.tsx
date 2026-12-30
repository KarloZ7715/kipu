import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { WifiOffIcon } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import {
  EmptyShiftsIllustration,
  NoRegisterIllustration,
} from '@/components/brand/cash-illustrations'
import { OpenShiftForm } from '@/components/cash/open-shift-form'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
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
  const online = useOnlineStatus()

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
      {user ? (
        <ShiftGate user={user} />
      ) : (
        <Skeleton className="h-48 w-full rounded-xl" aria-busy="true" />
      )}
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
      <LoadError
        title="No pudimos cargar las cajas"
        onRetry={() => void refetch()}
      />
    )
  }
  if (!data) {
    return <Skeleton className="h-48 w-full rounded-xl" aria-busy="true" />
  }

  const gate = resolveShiftGate(data, savedId)

  if (gate.kind === 'no-register') {
    return (
      <Blank>
        <NoRegisterIllustration />
        <h2 className={HEADING}>Tu negocio no tiene cajas activas</h2>
        <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
          {user.role === 'cashier'
            ? 'Pide a un administrador que configure una caja para vender.'
            : 'Este negocio no tiene cajas activas. Contacta a soporte o configura una caja desde la administración.'}
        </p>
      </Blank>
    )
  }

  if (gate.kind === 'closed') {
    const register =
      gate.registers.find((r) => r.id === (openingId ?? savedId)) ??
      gate.registers[0]
    return (
      <Blank>
        <EmptyShiftsIllustration />
        <h2 className={HEADING}>Abre el turno para vender</h2>
        <div className="mt-4 flex w-full max-w-sm flex-col gap-4 text-left">
          {gate.registers.length > 1 && (
            <RegisterPicker
              legend="Caja"
              registers={gate.registers}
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
        </div>
      </Blank>
    )
  }

  if (gate.kind === 'choose' || (changing && gate.open.length > 1)) {
    return (
      <div className="mx-auto w-full max-w-sm rounded-xl border border-border bg-card p-5 shadow-2xs">
        <RegisterPicker
          legend="¿Qué caja usa este equipo?"
          registers={gate.open}
          selectedId={gate.kind === 'ready' ? gate.register.id : null}
          onSelect={choose}
        />
      </div>
    )
  }

  return (
    <>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-border bg-card px-4 py-3">
        <Badge>{gate.register.name}</Badge>
        <p className="min-w-0 text-sm break-words text-muted-foreground">
          {user.full_name}
        </p>
        {gate.open.length > 1 && (
          <Button
            variant="outline"
            className="ml-auto h-11"
            onClick={() => setChanging(true)}
          >
            Cambiar caja
          </Button>
        )}
      </div>
      <Blank>
        <h2 className={HEADING}>Caja lista</h2>
        <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
          Aquí vas a escanear productos y armar la venta. Esta parte aún no está
          disponible.
        </p>
      </Blank>
    </>
  )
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
