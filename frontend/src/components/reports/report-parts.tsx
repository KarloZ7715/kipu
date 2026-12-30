import { useGetIdentity } from '@refinedev/core'
import { DownloadIcon } from 'lucide-react'
import { type ReactNode, useEffect } from 'react'
import { DateFilter } from '@/components/purchasing/date-filter'
import { NoMatchPurchasesIllustration } from '@/components/purchasing/purchasing-illustrations'
import { RestrictedAccess } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import type { Period } from '@/lib/reports'
import type { Principal } from '@/providers/auth-provider'

export const CARD = 'rounded-xl border border-border bg-card shadow-2xs'
export const TH = 'border-b border-border px-4 py-2.5'
export const TD = 'border-b border-border/60 px-4 py-3.5'

/** A page of the section, only for owners and admins. */
export function ReportPage({
  title,
  description,
  actions,
  children,
}: {
  title: string
  description?: string
  actions?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 px-4 py-6 sm:px-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-xl font-extrabold tracking-tight text-foreground">
            {title}
          </h1>
          {description && (
            <p className="mt-1 text-sm text-muted-foreground">
              {description}
            </p>
          )}
        </div>
        {actions}
      </div>
      {children}
    </div>
  )
}

export function ReportGate({
  title,
  children,
}: {
  title: string
  children: ReactNode
}) {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = `${title} · Reportes · Kipu`
  }, [title])
  if (!user) return null
  if (user.role !== 'owner' && user.role !== 'admin') {
    return (
      <RestrictedAccess title="Sin acceso a los reportes">
        Muestran costos y utilidades. Solo el propietario o un administrador
        pueden verlos.
      </RestrictedAccess>
    )
  }
  return children
}

export function ReportActions({
  period,
  onPeriod,
  fileUrl,
}: {
  /** Undefined when the report is of today only; null when it is not valid. */
  period?: Period | null
  onPeriod?: (from: string, to: string) => void
  /** Null when there is nothing to download. */
  fileUrl: string | null
}) {
  const label = (
    <>
      <DownloadIcon data-icon="inline-start" aria-hidden="true" />
      Descargar CSV
    </>
  )
  return (
    <div className="flex gap-2 max-sm:w-full max-sm:[&>*]:flex-1">
      {onPeriod && (
        <DateFilter
          from={period?.from ?? ''}
          to={period?.to ?? ''}
          allDates={false}
          onChange={onPeriod}
        />
      )}
      {fileUrl ? (
        <Button
          variant="outline"
          className="h-10 bg-card max-md:h-11"
          nativeButton={false}
          render={<a href={fileUrl} download />}
        >
          {label}
        </Button>
      ) : (
        <Button variant="outline" className="h-10 bg-card max-md:h-11" disabled>
          {label}
        </Button>
      )}
    </div>
  )
}

export function ReportBlank({
  illustration = <NoMatchPurchasesIllustration />,
  title,
  action,
  children,
}: {
  illustration?: ReactNode
  title: string
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="kx-blank">
      {illustration}
      <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-monte">
        {title}
      </h2>
      <p className="mt-1 max-w-[46ch] text-sm text-muted-foreground">
        {children}
      </p>
      {action && <div className="mt-4">{action}</div>}
    </div>
  )
}

export function BadPeriod({ onReset }: { onReset: () => void }) {
  return (
    <ReportBlank
      title="Elige otras fechas"
      action={
        <Button variant="outline" size="lg" onClick={onReset}>
          Ver este mes
        </Button>
      }
    >
      Un reporte cubre hasta un año, y la primera fecha va antes que la última.
    </ReportBlank>
  )
}
