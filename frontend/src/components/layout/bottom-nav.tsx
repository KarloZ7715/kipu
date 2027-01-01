import { useState } from 'react'
import { Link, useLocation } from 'react-router'
import {
  CountIcon,
  MoreIcon,
  PurchasesBoxIcon,
  SellIcon,
  ShelfIcon,
  TillIcon,
} from '@/components/brand/kipu-svgs'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { bottomNavItems, isNavActive, type NavId } from '@/lib/nav'
import type { Role } from '@/lib/roles'

const ICONS: Record<NavId, (props: { active?: boolean }) => React.ReactNode> = {
  sell: SellIcon,
  cash: TillIcon,
  inventory: CountIcon,
  purchases: PurchasesBoxIcon,
  catalog: ShelfIcon,
  more: MoreIcon,
}

const MORE_LINKS = [
  { to: '/catalogo/productos', label: 'Catálogo' },
  { to: '/compras', label: 'Compras' },
  { to: '/negocio', label: 'Negocio' },
  { to: '/reportes', label: 'Reportes' },
]

const ROW =
  'flex min-h-12 w-full items-center rounded-md px-3 text-left text-base font-medium hover:bg-muted disabled:opacity-50'

/** The navigation of screens narrower than 768px. */
export function BottomNav({
  role,
  attention,
  isLoggingOut,
  isTrustedDevice,
  onSwitchCashier,
  onLogout,
}: {
  role: Role
  attention: { count: number; label: string }
  isLoggingOut: boolean
  isTrustedDevice: boolean
  onSwitchCashier: () => void
  onLogout: () => void
}) {
  const { pathname } = useLocation()
  const [moreOpen, setMoreOpen] = useState(false)
  const close = (action?: () => void) => () => {
    setMoreOpen(false)
    action?.()
  }

  return (
    <>
      <nav
        aria-label="Principal"
        className="fixed inset-x-0 bottom-0 z-30 flex h-(--bottom-nav) border-t border-border bg-card pb-[env(safe-area-inset-bottom)] md:hidden"
      >
        {bottomNavItems(role).map(({ id, label, to }) => {
          const Icon = ICONS[id]
          const active = isNavActive(id, pathname)
          const content = (
            <>
              <span className="relative [&>svg]:size-[22px]">
                <Icon active={active} />
                {id === 'inventory' && attention.count > 0 && (
                  <span className="absolute -top-1 left-4 inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-destructive px-1 text-[10px] font-bold text-destructive-foreground tabular-nums">
                    <span aria-hidden="true">{attention.count}</span>
                    <span className="sr-only">{attention.label}</span>
                  </span>
                )}
              </span>
              <span>{label}</span>
              <svg
                aria-hidden="true"
                viewBox="0 0 32 4"
                className="bottom-item-cord"
              >
                <path d="M2 2.4 C9 1.2 20 1.4 30 2" />
              </svg>
            </>
          )
          return to ? (
            <Link
              key={id}
              to={to}
              className="bottom-item"
              data-active={active || undefined}
              aria-current={active ? 'page' : undefined}
            >
              {content}
            </Link>
          ) : (
            <button
              key={id}
              type="button"
              className="bottom-item"
              data-active={active || undefined}
              aria-haspopup="dialog"
              aria-expanded={moreOpen}
              onClick={() => setMoreOpen(true)}
            >
              {content}
            </button>
          )
        })}
      </nav>

      <Sheet open={moreOpen} onOpenChange={setMoreOpen}>
        <SheetContent
          side="bottom"
          className="max-h-[85dvh] gap-0 overflow-y-auto rounded-t-xl pb-[env(safe-area-inset-bottom)] md:hidden [&_[data-slot=sheet-close]]:size-11"
        >
          <SheetHeader>
            <SheetTitle>Más</SheetTitle>
          </SheetHeader>
          <div className="flex flex-col px-2 pb-3">
            {MORE_LINKS.map(({ to, label }) => (
              <Link key={to} to={to} onClick={close()} className={ROW}>
                {label}
              </Link>
            ))}
            <hr className="my-2 border-border" />
            <button
              type="button"
              className={ROW}
              onClick={close(onSwitchCashier)}
            >
              Cambiar cajero
            </button>
            <button
              type="button"
              className={ROW}
              disabled={isLoggingOut}
              onClick={close(onLogout)}
            >
              {isTrustedDevice ? 'Bloquear caja' : 'Cerrar sesión'}
            </button>
          </div>
        </SheetContent>
      </Sheet>
    </>
  )
}
