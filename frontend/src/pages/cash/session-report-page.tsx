import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeftIcon } from 'lucide-react'
import { type FormEvent, type ReactNode, useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { NoRegisterIllustration } from '@/components/brand/cash-illustrations'
import { PaymentTotals } from '@/components/cash/payment-totals'
import { ResultBadge } from '@/components/cash/result-badge'
import { ReasonField } from '@/components/inventory/form-parts'
import { LoadError } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import {
  describeDiscrepancy,
  formatDateTime,
  PAYMENT_LABELS,
} from '@/lib/cash'
import { formatCop } from '@/lib/money'
import { cn } from '@/lib/utils'
import { isUnconfirmed } from '@/lib/write-errors'
import { HistoryForbidden } from '@/pages/cash/shift-page'
import type { Principal } from '@/providers/auth-provider'
import {
  addCashSessionNote,
  type CashReport,
  cashErrorMessage,
  getCashReport,
} from '@/providers/cash-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-xl border border-border bg-card p-5 shadow-2xs">
      <h2 className="mb-3 text-sm font-bold">{title}</h2>
      {children}
    </section>
  )
}

function Line({
  label,
  cents,
  strong = false,
}: {
  label: string
  cents: number
  strong?: boolean
}) {
  return (
    <div
      className={cn(
        'flex justify-between gap-4 text-sm',
        strong && 'border-t border-border pt-2 font-bold',
      )}
    >
      <dt>{label}</dt>
      <dd className="tabular-nums">{formatCop(cents)}</dd>
    </div>
  )
}

function Variance({ cents }: { cents: number }) {
  const { tone } = describeDiscrepancy(cents)
  return (
    <div
      className={cn(
        'flex justify-between gap-4 text-sm font-bold',
        tone === 'short' && 'text-destructive',
      )}
    >
      <dt>{{ even: 'Cuadra', short: 'Faltan', over: 'Sobran' }[tone]}</dt>
      <dd className="tabular-nums">{formatCop(Math.abs(cents))}</dd>
    </div>
  )
}

function NoteForm({
  sessionId,
  onSaved,
  onStale,
}: {
  sessionId: string
  onSaved: () => void
  onStale: () => void
}) {
  const { mutate: checkError } = useOnError()
  const [note, setNote] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setError(null)
    if (!note.trim()) return
    setPending(true)
    try {
      await addCashSessionNote(sessionId, note.trim())
      setNote('')
      setSubmitted(false)
      onSaved()
    } catch (err) {
      checkError(err)
      if (isUnconfirmed(err)) {
        // Notes cannot be deleted, so a repeated one would stay.
        setError(
          'No sabemos si la nota quedó guardada. Mira si ya aparece arriba antes de intentar de nuevo.',
        )
        onStale()
      } else {
        setError(cashErrorMessage(err))
      }
    } finally {
      setPending(false)
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      noValidate
      className="mt-4 flex flex-col gap-3"
    >
      <ReasonField
        label="Agregar una nota"
        value={note}
        onChange={setNote}
        placeholder="El faltante fue un vuelto mal dado"
        error={submitted && !note.trim() ? 'Escribe la nota.' : undefined}
      />
      {error && <FieldError>{error}</FieldError>}
      <Button
        type="submit"
        variant="outline"
        className="self-start"
        disabled={pending}
      >
        {pending && <Spinner data-icon="inline-start" />}
        Guardar nota
      </Button>
    </form>
  )
}

function Report({
  report,
  isRefreshing,
  onRefresh,
  onNoteSaved,
}: {
  report: CashReport
  isRefreshing: boolean
  onRefresh: () => void
  onNoteSaved: () => void
}) {
  const { session, cash, sales } = report
  const isOpen = session.closed_at === null

  return (
    <>
      <div>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-xl font-extrabold tracking-tight break-words">
            {session.register_name}
          </h1>
          <ResultBadge discrepancyCents={session.discrepancy_cents} />
          {isOpen && (
            <Button
              variant="outline"
              size="sm"
              className="ml-auto"
              disabled={isRefreshing}
              onClick={onRefresh}
            >
              {isRefreshing && <Spinner data-icon="inline-start" />}
              Actualizar
            </Button>
          )}
        </div>
        <p className="text-sm text-muted-foreground">
          Abrió {session.opened_by_name} el {formatDateTime(session.opened_at)}
          {session.closed_at &&
            ` · Cerró ${session.closed_by_name} el ${formatDateTime(session.closed_at)}`}
        </p>
      </div>

      <div className="grid items-start gap-5 sm:grid-cols-2">
        <Block title="Efectivo">
          <dl className="flex flex-col gap-2">
            <Line label="Base inicial" cents={cash.opening_cents} />
            <Line label="Ventas en efectivo" cents={cash.sales_cents} />
            <Line label="Entradas" cents={cash.in_cents} />
            <Line label="Retiros" cents={-cash.out_cents} />
            {cash.refund_cents > 0 && (
              <Line label="Devoluciones" cents={-cash.refund_cents} />
            )}
            <Line
              label={isOpen ? 'Debe haber ahora' : 'Debía haber'}
              cents={cash.expected_cents}
              strong
            />
            {session.counted_cash_cents !== null && (
              <Line label="Contado" cents={session.counted_cash_cents} strong />
            )}
            {session.discrepancy_cents !== null && (
              <Variance cents={session.discrepancy_cents} />
            )}
          </dl>
        </Block>

        <Block title="Ventas">
          <dl className="flex flex-col gap-2">
            <div className="flex justify-between gap-4 text-sm">
              <dt>Número de ventas</dt>
              <dd className="tabular-nums">{sales.sale_count}</dd>
            </div>
            <Line label="Descuentos dados" cents={sales.discount_cents} />
            <Line label="Total vendido" cents={sales.total_cents} strong />
            {sales.cash_rounding_cents !== 0 && (
              <Line
                label="Redondeo del efectivo"
                cents={sales.cash_rounding_cents}
              />
            )}
          </dl>
          {report.payments.length > 0 && (
            <div className="mt-4 border-t border-border pt-4">
              <PaymentTotals totals={report.payments} />
            </div>
          )}
          {report.refunds.length > 0 && (
            <div className="mt-4 border-t border-border pt-4">
              <h3 className="mb-2 text-sm font-bold">Dinero devuelto</h3>
              <PaymentTotals
                totals={report.refunds}
                noun={['devolución', 'devoluciones']}
              />
            </div>
          )}
        </Block>
      </div>

      {report.digital_payments.length > 0 && (
        <Block title="Pagos por comprobar">
          <ul className="flex flex-col gap-3 text-sm">
            {report.digital_payments.map((payment) => (
              <li key={payment.id} className="flex justify-between gap-4">
                <div className="min-w-0">
                  <p>
                    {PAYMENT_LABELS[payment.method]}{' '}
                    <span className="break-all text-muted-foreground">
                      {payment.reference_code
                        ? `Ref. ${payment.reference_code}`
                        : 'Sin referencia'}
                    </span>
                  </p>
                  <p className="text-xs text-muted-foreground">
                    Venta {payment.sale_number} ·{' '}
                    {formatDateTime(payment.occurred_at)}
                  </p>
                </div>
                <span className="font-semibold tabular-nums">
                  {formatCop(payment.amount_cents)}
                </span>
              </li>
            ))}
          </ul>
        </Block>
      )}

      {report.movements.length > 0 && (
        <Block title="Entradas y retiros">
          <ul className="flex flex-col gap-3 text-sm">
            {report.movements.map((movement) => (
              <li key={movement.id} className="flex justify-between gap-4">
                <div className="min-w-0">
                  <p className="font-hand text-[20px] leading-6 font-bold break-words text-anil">
                    {movement.reason}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {movement.created_by_name} ·{' '}
                    {formatDateTime(movement.created_at)}
                    {movement.authorized_by_name &&
                      ` · Aprobó ${movement.authorized_by_name}`}
                  </p>
                </div>
                <span className="font-semibold tabular-nums">
                  {formatCop(
                    movement.movement_type === 'cash_out'
                      ? -movement.amount_cents
                      : movement.amount_cents,
                  )}
                </span>
              </li>
            ))}
          </ul>
        </Block>
      )}

      {!isOpen && (
        <Block title="Notas">
          {report.notes.length > 0 ? (
            <ul className="flex flex-col gap-3 text-sm">
              {report.notes.map((note) => (
                <li key={note.id}>
                  <p className="font-hand text-[20px] leading-6 font-bold break-words text-anil">
                    {note.note}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {note.created_by_name} · {formatDateTime(note.created_at)}
                  </p>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-sm text-muted-foreground">
              El conteo no se puede cambiar. Si hubo un error, explícalo aquí.
            </p>
          )}
          <NoteForm
            sessionId={session.id}
            onSaved={onNoteSaved}
            onStale={onRefresh}
          />
        </Block>
      )}
    </>
  )
}

export function CashSessionReportPage() {
  const { data: user } = useGetIdentity<Principal>()
  const { sessionId = '' } = useParams()
  useEffect(() => {
    document.title = 'Turno · Kipu'
  }, [])
  if (!user) return null
  if (user.role !== 'owner' && user.role !== 'admin') return <HistoryForbidden role={user.role} />
  return <LoadedReport key={sessionId} sessionId={sessionId} />
}

function LoadedReport({ sessionId }: { sessionId: string }) {
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const queryClient = useQueryClient()
  const queryKey = ['cash-session', sessionId]
  const { data, error, isFetching, refetch } = useQuery({
    queryKey,
    queryFn: () => getCashReport(sessionId),
    retry: false,
  })
  const status = getCatalogErrorStatus(error)
  // An ID that is not a UUID answers 422.
  const notFound = status === 404 || status === 422

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <Link
        to="/caja/turnos"
        className="inline-flex items-center gap-1 self-start text-sm font-medium text-muted-foreground hover:text-foreground"
      >
        <ChevronLeftIcon className="size-4" aria-hidden="true" />
        Historial de turnos
      </Link>
      {data ? (
        <Report
          report={data}
          isRefreshing={isFetching}
          onRefresh={() => void refetch()}
          onNoteSaved={() => {
            showSuccess('Nota guardada')
            void queryClient.invalidateQueries({ queryKey })
          }}
        />
      ) : notFound ? (
        <div className="kx-blank rounded-xl border border-border bg-card">
          <NoRegisterIllustration />
          <h1 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
            No encontramos este turno
          </h1>
        </div>
      ) : error ? (
        <LoadError
          title="No pudimos cargar el turno"
          onRetry={() => void refetch()}
        />
      ) : (
        <Skeleton className="h-72 w-full rounded-xl" aria-busy="true" />
      )}
    </div>
  )
}
