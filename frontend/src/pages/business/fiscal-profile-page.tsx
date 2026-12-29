import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { FiscalIdentityDialog } from '@/components/fiscal/fiscal-identity-dialog'
import {
  ISSUANCE_LABELS,
  OBLIGATION_LABELS,
  PERSON_TYPE_LABELS,
  TAX_REGIME_LABELS,
  formatDocument,
  isUnconfirmed,
} from '@/components/fiscal/fiscal-labels'
import { FiscalProfileDialog } from '@/components/fiscal/fiscal-profile-dialog'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { dateInColombia, formatLongDate, todayInColombia } from '@/lib/dates'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  type FiscalHistory,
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

function CurrentProfile({
  profile,
  actions,
}: {
  profile: FiscalProfile
  actions: ReactNode
}) {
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
      <div className="mt-5 flex flex-wrap gap-2 border-t border-border/60 pt-4">
        {actions}
      </div>
    </section>
  )
}

/** Every visible field of a profile, as label and value. */
function describe(profile: FiscalProfile): [string, string][] {
  return [
    ['Nombre o razón social', profile.legal_name],
    ['Documento', formatDocument(profile)],
    [
      'Tipo de persona',
      profile.person_type
        ? PERSON_TYPE_LABELS[profile.person_type]
        : OBLIGATION_LABELS.unknown,
    ],
    ['Régimen de IVA', TAX_REGIME_LABELS[profile.tax_regime]],
    ['Régimen Simple', profile.is_simple_regime ? 'Sí' : 'No'],
    [
      'Responsabilidades del RUT',
      profile.rut_responsibilities.join(', ') || 'Sin registrar',
    ],
    [
      'Facturación electrónica',
      OBLIGATION_LABELS[profile.invoicing_obligation],
    ],
    ['Comprobantes', ISSUANCE_LABELS[profile.issuance_mode]],
  ]
}

/** The fields of a profile, or only those that differ from `previous`. */
function ProfileFields({
  profile,
  previous,
}: {
  profile: FiscalProfile
  previous: FiscalProfile | undefined
}) {
  const before = previous && describe(previous)
  const rows = describe(profile)
    .map(([label, value], index) => ({ label, value, old: before?.[index][1] }))
    .filter((row) => row.value !== row.old)

  if (rows.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        Mismos datos que el perfil anterior.
      </p>
    )
  }
  return (
    <dl className="flex flex-col gap-1 text-sm">
      {rows.map((row) => (
        <div key={row.label} className="flex flex-wrap gap-x-1.5">
          <dt className="text-muted-foreground">{row.label}:</dt>
          <dd className="min-w-0 break-words text-foreground">
            {row.old !== undefined && (
              <span className="text-muted-foreground">
                <span className="sr-only">antes </span>
                {row.old}
                <span aria-hidden="true"> → </span>
                <span className="sr-only">, ahora </span>
              </span>
            )}
            {row.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function savedOn(profile: FiscalProfile): string {
  return formatLongDate(dateInColombia(profile.created_at))
}

/** What each correction of a start date changed, newest first. */
function Corrections({ revisions }: { revisions: FiscalProfile[] }) {
  const [open, setOpen] = useState(false)
  const count = revisions.length - 1
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="-ml-2 text-xs text-muted-foreground"
          />
        }
      >
        <ChevronDownIcon
          data-icon="inline-start"
          className={
            open ? 'rotate-180 transition-transform' : 'transition-transform'
          }
        />
        {count === 1 ? '1 corrección' : `${count} correcciones`}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ol className="mt-1 flex flex-col gap-3 border-l-2 border-border pl-3.5">
          {revisions.slice(0, -1).map((revision, index) => (
            <li key={revision.id} className="flex flex-col gap-1">
              <ProfileFields
                profile={revision}
                previous={revisions[index + 1]}
              />
              {revision.correction_reason && (
                <p className="text-sm break-words text-foreground">
                  <span className="text-muted-foreground">Motivo:</span>{' '}
                  {revision.correction_reason}
                </p>
              )}
              <p className="text-xs text-muted-foreground">
                {revision.created_by_name
                  ? `Corregido por ${revision.created_by_name}`
                  : 'Corregido'}{' '}
                el {savedOn(revision)}
              </p>
            </li>
          ))}
        </ol>
      </CollapsibleContent>
    </Collapsible>
  )
}

function HistoryItem({
  profile,
  previous,
  superseded,
  status,
  onCorrect,
}: {
  profile: FiscalProfile
  /** The profile in force right before this one, if any. */
  previous: FiscalProfile | undefined
  /** Replaced revisions of this start date, newest first. */
  superseded: FiscalProfile[]
  status: 'current' | 'scheduled' | 'past'
  /** Set when this profile can be corrected from the list. */
  onCorrect?: () => void
}) {
  const revisions = [profile, ...superseded]
  const original = revisions[revisions.length - 1]
  const start = formatLongDate(profile.valid_from)

  return (
    <li className="flex flex-col gap-2 border-b border-border/60 px-5 py-4 last:border-b-0">
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="text-sm font-semibold text-foreground">
            Desde el {start}
          </span>
          {status === 'current' && <Badge>Vigente</Badge>}
          {status === 'scheduled' && (
            <Badge variant="outline">Programado</Badge>
          )}
        </div>
        {onCorrect && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="-my-1"
            aria-label={`Corregir el perfil del ${start}`}
            onClick={onCorrect}
          >
            Corregir
          </Button>
        )}
      </div>
      <ProfileFields profile={profile} previous={previous} />
      <p className="text-xs text-muted-foreground">
        {original.created_by_name
          ? `Registrado por ${original.created_by_name}`
          : 'Perfil inicial, registrado'}{' '}
        el {savedOn(original)}
      </p>
      {superseded.length > 0 && <Corrections revisions={revisions} />}
    </li>
  )
}

type OpenDialog =
  | { kind: 'change' }
  // The date, not the ID, so a reload picks the newest revision.
  | { kind: 'correct'; validFrom: string }
  | { kind: 'identity' }

export function FiscalProfilePage() {
  const { data: user } = useGetIdentity<Principal>()
  const isOwner = user?.role === 'owner'
  const queryClient = useQueryClient()
  const { showSuccess } = useKipuToast()
  const [dialog, setDialog] = useState<OpenDialog | null>(null)

  const queryKey = ['fiscal-profiles', user?.user_id]
  const { mutate: checkError } = useOnError()
  const { data, error, isError, refetch } = useQuery({
    queryKey,
    queryFn: getFiscalHistory,
    // A null identity means the session expired: the request then fails with
    // 401 and leads to the login page instead of loading forever.
    enabled: isOwner || user === null,
    // An expired session does not recover by retrying.
    retry: (count, err) => getCatalogErrorStatus(err) !== 401 && count < 3,
  })

  // Redirects to the login page when the session expired.
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  useEffect(() => {
    const previousTitle = document.title
    document.title = 'Perfil fiscal · Kipu'
    return () => {
      document.title = previousTitle
    }
  }, [])

  const profiles = data?.items ?? []
  const current = profiles.find((profile) => profile.id === data?.current_id)
  const today = todayInColombia()
  const target =
    dialog?.kind === 'correct'
      ? profiles.find((profile) => profile.valid_from === dialog.validFrom)
      : undefined

  const correct = (profile: FiscalProfile) =>
    setDialog({ kind: 'correct', validFrom: profile.valid_from })

  const finish = (history: FiscalHistory, message: string) => {
    queryClient.setQueryData(queryKey, history)
    setDialog(null)
    showSuccess(message)
  }

  const finishProfile = (history: FiscalHistory, validFrom: string) => {
    const saved = history.items.find(
      (profile) => profile.valid_from === validFrom,
    )
    if (target) {
      finish(
        history,
        saved?.id === target.id
          ? 'Los datos ya estaban así'
          : isUnconfirmed(target)
            ? 'Datos confirmados'
            : 'Datos corregidos',
      )
      return
    }
    finish(
      history,
      saved?.id === history.current_id
        ? 'Perfil fiscal actualizado'
        : validFrom > today
          ? `Cambio programado para el ${formatLongDate(validFrom)}`
          : 'Cambio guardado en el historial. El perfil vigente sigue igual.',
    )
  }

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
        {current && current.person_type !== null && (
          <Button onClick={() => setDialog({ kind: 'change' })}>
            Registrar cambio
          </Button>
        )}
      </div>

      {user && !isOwner ? (
        <div className="rounded-xl border border-border bg-card">
          <RestrictedAccess
            as="h2"
            back={false}
            title="Sin acceso al perfil fiscal"
          >
            Solo el propietario puede ver el perfil fiscal.
          </RestrictedAccess>
        </div>
      ) : isError && !data ? (
        <div className="rounded-xl border border-border bg-card">
          <LoadError
            title="No pudimos cargar el perfil fiscal"
            onRetry={() => refetch()}
          />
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
              <Button onClick={() => correct(current)}>
                Confirmar datos
              </Button>
            </div>
          )}

          <CurrentProfile
            profile={current}
            actions={
              <>
                {!isUnconfirmed(current) && (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => correct(current)}
                  >
                    Corregir datos
                  </Button>
                )}
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setDialog({ kind: 'identity' })}
                >
                  Corregir NIT o tipo de persona
                </Button>
              </>
            }
          />

          <section aria-labelledby="fiscal-history-title">
            <h2
              id="fiscal-history-title"
              className="mb-2 text-sm font-bold text-foreground"
            >
              Historial
            </h2>
            <ol className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
              {profiles.map((profile, index) => (
                <HistoryItem
                  key={profile.valid_from}
                  profile={profile}
                  previous={profiles[index + 1]}
                  superseded={data.superseded.filter(
                    (old) => old.valid_from === profile.valid_from,
                  )}
                  onCorrect={
                    profile.id === current.id
                      ? undefined
                      : () => correct(profile)
                  }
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

          {(dialog?.kind === 'change' || target) && (
            <FiscalProfileDialog
              current={current}
              target={target ?? null}
              profiles={profiles}
              onClose={() => setDialog(null)}
              onStale={() => void refetch()}
              onSaved={finishProfile}
            />
          )}
          {dialog?.kind === 'identity' && (
            <FiscalIdentityDialog
              current={current}
              onClose={() => setDialog(null)}
              onStale={() => void refetch()}
              onSaved={(history) =>
                finish(
                  history,
                  history.current_id === current.id
                    ? 'Los datos ya estaban así'
                    : 'Corregido en todo el historial',
                )
              }
            />
          )}
        </>
      )}
    </div>
  )
}
