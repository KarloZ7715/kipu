import { ChevronLeftIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { ConnectionErrorIllustration } from '@/components/brand/connection-error-illustration'
import { RestrictedAccessIllustration } from '@/components/brand/state-illustrations'
import { Button } from '@/components/ui/button'

/** Something could not load. `compact` is for sheets and dialogs. */
export function LoadError({
  title,
  onRetry,
  compact = false,
}: {
  title: string
  onRetry: () => void
  compact?: boolean
}) {
  return (
    <div role="alert" className="kx-blank">
      <ConnectionErrorIllustration compact={compact} />
      <h2
        className={
          compact
            ? 'mt-4 font-hand text-[27px] leading-[30px] font-bold text-balance text-foreground'
            : 'mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-foreground'
        }
      >
        {title}
      </h2>
      <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
        Revisa tu conexión e intenta otra vez.
      </p>
      <Button variant="outline" size="lg" className="mt-4" onClick={onRetry}>
        Reintentar
      </Button>
    </div>
  )
}

/** The signed-in role cannot open this page. `as` keeps one h1 per page. */
export function RestrictedAccess({
  title,
  children,
  as: Heading = 'h1',
  back = true,
}: {
  title: string
  children: ReactNode
  as?: 'h1' | 'h2'
  back?: boolean
}) {
  return (
    <div className="kx-blank mx-auto max-w-2xl">
      <RestrictedAccessIllustration />
      <Heading className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-foreground">
        {title}
      </Heading>
      <p className="mt-1 max-w-[46ch] text-sm text-pretty text-muted-foreground">
        {children}
      </p>
      {back && (
        <Button
          variant="outline"
          size="lg"
          className="mt-4"
          nativeButton={false}
          render={<Link to="/catalogo/productos" />}
        >
          <ChevronLeftIcon data-icon="inline-start" />
          Volver a productos
        </Button>
      )}
    </div>
  )
}
