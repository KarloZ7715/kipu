import { useGetIdentity } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type ReactNode, useEffect, useState } from 'react'
import { FiscalChangeDialog } from '@/components/fiscal/fiscal-change-dialog'
import {
  ISSUANCE_LABELS,
  OBLIGATION_LABELS,
  PERSON_TYPE_LABELS,
  TAX_REGIME_LABELS,
  formatDocument,
  isUnconfirmed,
} from '@/components/fiscal/fiscal-labels'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { formatLongDate, todayInColombia } from '@/lib/dates'
import type { Principal } from '@/providers/auth-provider'
import {
  type FiscalProfile,
  getFiscalHistory,
} from '@/providers/fiscal-provider'

function Unconfirmed() {
  return (
    <span className="font-semibold text-maiz-ink">
      {OBLIGATION_LABELS.unknown}
    </span>
  )
}

function Detail({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium break-words text-foreground">
        {children}
      </dd>
    </div>
  )
}

function CurrentProfile({ profile }: { profile: FiscalProfile }) {
  return (
    <section
      aria-labelledby="current-profile-title"
      className="rounded-xl border border-border bg-card p-5 shadow-2xs"
    >
      <h2
        id="current-profile-title"
        className="text-base font-bold break-words text-foreground"
      >
        {profile.legal_name}
      </h2>
      <p className="text-sm text-muted-foreground tabular-nums">
        {formatDocument(profile)}
      </p>
      <dl className="mt-5 grid gap-x-6 gap-y-4 sm:grid-cols-2">
        <Detail label="Tipo de persona">
          {profile.person_type ? (
            PERSON_TYPE_LABELS[profile.person_type]
          ) : (
            <Unconfirmed />
          )}
        </Detail>
        <Detail label="Régimen de IVA">
          {TAX_REGIME_LABELS[profile.tax_regime]}
        </Detail>
        <Detail label="Facturación electrónica">
          {profile.invoicing_obligation === 'unknown' ? (
            <Unconfirmed />
          ) : (
            OBLIGATION_LABELS[profile.invoicing_obligation]
          )}
        </Detail>
        <Detail label="Comprobantes">
          {ISSUANCE_LABELS[profile.issuance_mode]}
        </Detail>
        <Detail label="Régimen Simple">
          {profile.is_simple_regime ? 'Sí' : 'No'}
        </Detail>
        <Detail label="Responsabilidades del RUT">
          {profile.rut_responsibilities.join(', ') || 'Sin registrar'}
        </Detail>
      </dl>
    </section>
  )
}

function HistoryItem({
  profile,
  status,
}: {
  profile: FiscalProfile
  status: 'current' | 'scheduled' | 'past'
}) {
  return (
    <li className="flex flex-col gap-1 border-b border-border/60 px-5 py-4 last:border-b-0">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-semibold text-foreground">
          Desde el {formatLongDate(profile.valid_from)}
        </span>
        {status === 'current' && <Badge>Vigente</Badge>}
        {status === 'scheduled' && <Badge variant="outline">Programado</Badge>}
      </div>
      <p className="text-sm break-words text-foreground">
        {profile.legal_name}
        {' · '}
        {TAX_REGIME_LABELS[profile.tax_regime]}
        {profile.is_simple_regime && ' · Régimen Simple'}
      </p>
      <p className="text-xs text-muted-foreground">
        Facturación electrónica:{' '}
        {OBLIGATION_LABELS[profile.invoicing_obligation]}
        {' · '}
        {profile.created_by_name
          ? `Registrado por ${profile.created_by_name}`
          : 'Perfil inicial'}
      </p>
    </li>
  )
}

export function FiscalProfilePage() {
  const { data: user } = useGetIdentity<Principal>()
  const isOwner = user?.role === 'owner'
  const queryClient = useQueryClient()
  const { showSuccess } = useKipuToast()
  const [dialogOpen, setDialogOpen] = useState(false)

  const queryKey = ['fiscal-profiles', user?.user_id]
  const { data, isError, refetch } = useQuery({
    queryKey,
    queryFn: getFiscalHistory,
    enabled: isOwner,
  })

  useEffect(() => {
    document.title = 'Perfil fiscal · Kipu'
  }, [])

  const profiles = data?.items ?? []
  const current = profiles.find((profile) => profile.id === data?.current_id)
  const today = todayInColombia()

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-extrabold tracking-tight text-foreground">
            Perfil fiscal
          </h1>
          <p className="text-sm text-muted-foreground">
            Los datos de tu RUT que Kipu usa en compras, ventas y facturas.
          </p>
        </div>
        {current && !isUnconfirmed(current) && (
          <Button onClick={() => setDialogOpen(true)}>Registrar cambio</Button>
        )}
      </div>

      {user && !isOwner ? (
        <p className="rounded-xl border border-border bg-card px-5 py-10 text-center text-sm text-muted-foreground">
          Solo el propietario puede ver el perfil fiscal.
        </p>
      ) : isError && !data ? (
        <div className="flex flex-col items-center gap-3 rounded-xl border border-border bg-card px-6 py-12 text-center">
          <p className="text-sm font-semibold text-destructive">
            No pudimos cargar el perfil fiscal.
          </p>
          <Button variant="outline" size="sm" onClick={() => refetch()}>
            Reintentar
          </Button>
        </div>
      ) : !data ? (
        <div className="flex flex-col gap-5" aria-busy="true">
          <Skeleton className="h-56 w-full rounded-xl" />
          <Skeleton className="h-28 w-full rounded-xl" />
        </div>
      ) : !current ? (
        <p className="rounded-xl border border-border bg-card px-5 py-10 text-center text-sm text-muted-foreground">
          Tu negocio aún no tiene perfil fiscal. Escríbenos para crearlo.
        </p>
      ) : (
        <>
          {isUnconfirmed(current) && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-paper-note px-5 py-4">
              <p className="min-w-0 flex-1 basis-64 text-sm text-foreground">
                Faltan datos por confirmar. Puedes seguir usando Kipu mientras
                tanto.
              </p>
              <Button onClick={() => setDialogOpen(true)}>
                Confirmar datos
              </Button>
            </div>
          )}

          <CurrentProfile profile={current} />

          <section aria-labelledby="fiscal-history-title">
            <h2
              id="fiscal-history-title"
              className="mb-2 text-sm font-bold text-foreground"
            >
              Historial
            </h2>
            <ol className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
              {profiles.map((profile) => (
                <HistoryItem
                  key={profile.id}
                  profile={profile}
                  status={
                    profile.id === current.id
                      ? 'current'
                      : profile.valid_from > today
                        ? 'scheduled'
                        : 'past'
                  }
                />
              ))}
            </ol>
          </section>

          {dialogOpen && (
            <FiscalChangeDialog
              current={current}
              profiles={profiles}
              onClose={() => setDialogOpen(false)}
              onConflict={() => void refetch()}
              onSaved={(history, validFrom) => {
                queryClient.setQueryData(queryKey, history)
                setDialogOpen(false)
                showSuccess(
                  validFrom > today
                    ? `Cambio programado para el ${formatLongDate(validFrom)}`
                    : 'Perfil fiscal actualizado',
                )
              }}
            />
          )}
        </>
      )}
    </div>
  )
}
