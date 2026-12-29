import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { Link, useSearchParams } from 'react-router'
import { EmptyShiftsIllustration } from '@/components/brand/cash-illustrations'
import { ResultBadge } from '@/components/cash/result-badge'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import { LoadError } from '@/components/state-blocks'
import { formatDateTime } from '@/lib/cash'
import { formatCop } from '@/lib/money'
import { HistoryForbidden } from '@/pages/cash/shift-page'
import type { Principal } from '@/providers/auth-provider'
import { type CashSession, getCashSessions } from '@/providers/cash-provider'

const PAGE_SIZE = 20

function SessionRow({ session }: { session: CashSession }) {
  return (
    <li className="border-b border-border last:border-b-0">
      <Link
        to={`/caja/turnos/${session.id}`}
        className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-5 py-4 hover:bg-muted/50 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-monte"
      >
        <div className="min-w-0 flex-1 basis-56">
          <p className="text-sm font-semibold break-words">
            {session.register_name}
            <span className="font-normal text-muted-foreground">
              {' '}
              · {formatDateTime(session.opened_at)}
            </span>
          </p>
          <p className="text-sm break-words text-muted-foreground">
            {session.closed_by_name
              ? `Cerró ${session.closed_by_name}`
              : `Abrió ${session.opened_by_name}`}
          </p>
        </div>
        <div className="flex items-center gap-3 text-sm tabular-nums">
          {session.counted_cash_cents !== null && (
            <span className="text-muted-foreground">
              Contado {formatCop(session.counted_cash_cents)}
            </span>
          )}
          <ResultBadge discrepancyCents={session.discrepancy_cents} />
        </div>
      </Link>
    </li>
  )
}

export function CashSessionsPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Historial de turnos · Kipu'
  }, [])
  if (!user) return null
  if (user.role !== 'owner' && user.role !== 'admin') return <HistoryForbidden role={user.role} />
  return <Sessions />
}

function Sessions() {
  const { mutate: checkError } = useOnError()
  const [params, setParams] = useSearchParams()
  const rawPage = Number(params.get('page') ?? '1')
  const page = Number.isInteger(rawPage) && rawPage > 0 ? rawPage : 1
  const { data, error, isError, refetch } = useQuery({
    queryKey: ['cash-sessions', page],
    queryFn: () =>
      getCashSessions({ limit: PAGE_SIZE, offset: (page - 1) * PAGE_SIZE }),
    retry: false,
  })

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <div>
        <h1 className="text-xl font-extrabold tracking-tight">
          Historial de turnos
        </h1>
        <p className="text-sm text-muted-foreground">
          Cómo cerró cada caja. Los cajeros no ven esta página.
        </p>
      </div>
      <div className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
        {isError && !data ? (
          <LoadError
            title="No pudimos cargar los turnos"
            onRetry={() => void refetch()}
          />
        ) : !data ? (
          <ListSkeleton />
        ) : data.items.length === 0 ? (
          page > 1 ? (
            <p className="px-5 py-10 text-center text-sm text-muted-foreground">
              No hay turnos en esta página.
            </p>
          ) : (
            <div className="kx-blank">
              <EmptyShiftsIllustration />
              <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
                Aún no hay turnos
              </h2>
              <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
                Aparecen aquí cuando abras una caja.
              </p>
            </div>
          )
        ) : (
          <ul>
            {data.items.map((session) => (
              <SessionRow key={session.id} session={session} />
            ))}
          </ul>
        )}
        {data && (
          <Pager
            page={page}
            total={data.total}
            pageSize={PAGE_SIZE}
            onPageChange={(next) => setParams({ page: String(next) })}
          />
        )}
      </div>
    </div>
  )
}
