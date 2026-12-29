import { useGetIdentity, useLogout } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { LogOutIcon } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { Link, NavLink, Outlet, useLocation } from 'react-router'
import {
  AlertsIcon,
  CountIcon,
  DiscountIcon,
  DrawerCabinetIcon,
  FiscalIcon,
  KipuLogo,
  NavCord,
  PurchasesBoxIcon,
  ReceiptIcon,
  ShelfIcon,
  ShiftsIcon,
  SuppliersBookIcon,
  TapeStrip,
  TillIcon,
  UsersIcon,
} from '@/components/brand/kipu-svgs'
import { Button } from '@/components/ui/button'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { alertsBadge } from '@/lib/lots'
import { clearAllDrafts } from '@/lib/purchase-draft'
import { type Role, ROLE_LABELS } from '@/lib/roles'
import type { Principal } from '@/providers/auth-provider'
import { getStockAlerts } from '@/providers/inventory-provider'

const STOCK_ROLES: Role[] = ['owner', 'admin', 'warehouse']
const MANAGER_ROLES: Role[] = ['owner', 'admin']
const CASH_ROLES: Role[] = ['owner', 'admin', 'cashier']

type Section = {
  prefix: string
  title: string
  navLabel: string
  /** Null lets every role see the section. */
  roles: Role[] | null
  items: {
    to: string
    label: string
    icon: (props: { active?: boolean }) => React.ReactNode
    end?: boolean
    roles?: Role[]
  }[]
}

const SECTIONS: Section[] = [
  {
    prefix: '/caja',
    title: 'Caja',
    navLabel: 'Secciones de caja',
    roles: CASH_ROLES,
    items: [
      { to: '/caja', label: 'Turno', icon: TillIcon, end: true },
      { to: '/caja/ventas', label: 'Ventas', icon: ReceiptIcon },
      {
        to: '/caja/turnos',
        label: 'Turnos',
        icon: ShiftsIcon,
        roles: MANAGER_ROLES,
      },
    ],
  },
  {
    roles: null,
    prefix: '/catalogo',
    title: 'Catálogo',
    navLabel: 'Secciones del catálogo',
    items: [
      { to: '/catalogo/productos', label: 'Productos', icon: ShelfIcon },
      {
        to: '/catalogo/categorias',
        label: 'Categorías',
        icon: DrawerCabinetIcon,
      },
    ],
  },
  {
    prefix: '/inventario',
    title: 'Inventario',
    navLabel: 'Secciones de inventario',
    roles: STOCK_ROLES,
    items: [
      { to: '/inventario/alertas', label: 'Alertas', icon: AlertsIcon },
      { to: '/inventario/conteo', label: 'Conteo', icon: CountIcon },
    ],
  },
  {
    prefix: '/negocio',
    title: 'Negocio',
    navLabel: 'Secciones del negocio',
    roles: MANAGER_ROLES,
    items: [
      {
        to: '/negocio/fiscal',
        label: 'Perfil fiscal',
        icon: FiscalIcon,
        roles: ['owner'],
      },
      { to: '/negocio/usuarios', label: 'Usuarios', icon: UsersIcon },
      { to: '/negocio/descuentos', label: 'Descuentos', icon: DiscountIcon },
    ],
  },
  {
    roles: STOCK_ROLES,
    prefix: '/compras',
    title: 'Compras',
    navLabel: 'Secciones de compras',
    items: [
      { to: '/compras', label: 'Compras', icon: PurchasesBoxIcon, end: true },
      {
        to: '/compras/proveedores',
        label: 'Proveedores',
        icon: SuppliersBookIcon,
      },
    ],
  },
]

/** The curved underline of a top bar link. */
function Underline() {
  return (
    <svg aria-hidden="true" viewBox="0 0 64 8" preserveAspectRatio="none">
      <path pathLength={1} d="M2 5 C16 2 34 3 62 3.5" />
    </svg>
  )
}

export function AppShell() {
  const { pathname } = useLocation()
  const { data: user } = useGetIdentity<Principal>()
  const { mutate: logout, isPending: isLoggingOut } = useLogout()
  const queryClient = useQueryClient()
  const { showError } = useKipuToast()

  // On narrow screens the top bar scrolls: keep the current section in sight.
  const topNav = useRef<HTMLElement>(null)
  useEffect(() => {
    topNav.current
      ?.querySelector('[aria-current="page"]')
      ?.scrollIntoView?.({ inline: 'nearest', block: 'nearest' })
  }, [pathname, user?.role])

  const handleLogout = () => {
    logout(undefined, {
      onSuccess: (result) => {
        if (result.success) {
          clearAllDrafts()
          queryClient.clear()
          return
        }
        showError(
          result.error?.message ||
            'No pudimos cerrar la sesión. Intenta de nuevo.',
        )
      },
      onError: () => {
        showError('No pudimos cerrar la sesión. Intenta de nuevo.')
      },
    })
  }

  const isCatalogSection = pathname.startsWith('/catalogo')
  const isPurchasingSection = pathname.startsWith('/compras')
  const isSuppliersRoute = pathname.startsWith('/compras/proveedores')
  const allows = (roles?: Role[] | null) =>
    !roles || Boolean(user && roles.includes(user.role))
  // Receiving a purchase takes the whole screen.
  const section =
    pathname === '/compras/nueva'
      ? undefined
      : SECTIONS.find(
          (item) => pathname.startsWith(item.prefix) && allows(item.roles),
        )
  const items = section?.items.filter((item) => allows(item.roles)) ?? []

  // Read once per visit and after stock writes; never polled.
  const alerts = useQuery({
    queryKey: ['stock-alerts'],
    queryFn: getStockAlerts,
    enabled: allows(STOCK_ROLES),
    retry: false,
  })
  const attention = alertsBadge(
    alerts.data?.negative_count ?? 0,
    alerts.data?.expired_count ?? 0,
  )
  const badge = (to: string) =>
    to === '/inventario/alertas' && attention.count > 0 ? (
      <span className="ml-auto inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-destructive px-1.5 text-[11px] font-bold text-destructive-foreground tabular-nums">
        <span aria-hidden="true">{attention.count}</span>
        <span className="sr-only">{attention.label}</span>
      </span>
    ) : null
  const isKardexRoute = pathname.endsWith('/kardex')
  const isReadOnly = user?.role === 'cashier' || user?.role === 'warehouse'

  const tipText = pathname.startsWith('/caja/turnos') && allows(MANAGER_ROLES)
    ? 'Abre cualquier turno para revisar el cuadre, los retiros y las notas del cierre.'
    : pathname.startsWith('/caja/ventas')
    ? 'Si la impresora falla, la venta ya quedó guardada: ábrela aquí y reimprime el tiquete.'
    : pathname.startsWith('/caja')
    ? 'Cuenta el efectivo antes de cerrar: el conteo queda fijo y no se puede corregir.'
    : pathname.startsWith('/inventario')
    ? 'Escanea productos en Conteo para cuadrar existencias sin esperar al cierre.'
    : pathname.startsWith('/negocio')
      ? user?.role === 'admin'
        ? 'Configura un PIN de supervisor de 6 dígitos para autorizar ajustes y bajas de lote.'
        : 'Los cambios fiscales quedan en historial y aplican a las ventas desde su fecha.'
      : isPurchasingSection
        ? isSuppliersRoute
          ? isReadOnly
            ? 'Puedes consultar proveedores y registrar compras. Solo propietario o administrador puede crear o editar proveedores.'
            : 'Al desactivar un proveedor ya no aparece en Nueva compra, pero conserva todo su historial de facturas.'
          : 'En Nueva compra escanea códigos con tu lector USB en cualquier campo y usa Ctrl+Enter para registrar.'
        : isKardexRoute
          ? '¿El conteo no te cuadra? Empieza por las bajas y los ajustes.'
          : isReadOnly
            ? 'Puedes consultar precios, presentaciones y escanear códigos. Solo propietario o administrador puede editar.'
            : pathname.startsWith('/catalogo/categorias')
              ? 'Al eliminar una categoría tus productos no se borran: solo quedan sin categoría asignada.'
              : 'Usa F2 para buscar al instante o escanea un código de barras con tu lector USB desde la lista de Productos.'

  return (
    <div className="flex min-h-screen flex-col bg-background text-foreground">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-primary focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:text-primary-foreground"
      >
        Ir al contenido principal
      </a>

      {/* Hybrid TopBar */}
      <header className="sticky top-0 z-30 flex h-14 items-center justify-between border-b border-border bg-card/95 px-2 sm:px-5 backdrop-blur-xs">
        <div className="flex min-w-0 items-center gap-2 sm:gap-8">
          <NavLink
            to="/"
            className="brand-link flex items-center gap-2.5 text-foreground focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-monte"
          >
            <KipuLogo size={28} />
            <span className="sr-only sm:not-sr-only text-[17px] font-extrabold tracking-tight text-foreground">
              Kipu
            </span>
          </NavLink>

          <nav
            ref={topNav}
            aria-label="Principal"
            className="flex min-w-0 items-center gap-2 overflow-x-auto py-2.5 [scrollbar-width:none] sm:gap-6"
          >
            <NavLink to="/" end className="top-link max-sm:hidden!">
              Inicio
              <Underline />
            </NavLink>
            {allows(CASH_ROLES) && (
              <NavLink to="/caja" className="top-link">
                Caja
                <Underline />
              </NavLink>
            )}
            <Link
              to="/catalogo/productos"
              className="top-link"
              aria-current={isCatalogSection ? 'page' : undefined}
            >
              Catálogo
              <Underline />
            </Link>
            {allows(STOCK_ROLES) && (
              <>
                <Link
                  to="/inventario/alertas"
                  className="top-link"
                  aria-current={
                    pathname.startsWith('/inventario') ? 'page' : undefined
                  }
                >
                  Inventario
                  <Underline />
                </Link>
                <NavLink to="/compras" className="top-link">
                  Compras
                  <Underline />
                </NavLink>
              </>
            )}
            {allows(MANAGER_ROLES) && (
              <NavLink to="/negocio" className="top-link">
                Negocio
                <Underline />
              </NavLink>
            )}
          </nav>
        </div>

        <div className="flex items-center gap-3">
          {user && (
            <div className="hidden items-center gap-2 text-right sm:flex">
              <div className="flex flex-col">
                <span className="text-xs font-semibold leading-tight text-foreground">
                  {user.full_name}
                </span>
                <span className="text-[11px] leading-tight text-muted-foreground">
                  {ROLE_LABELS[user.role]}
                </span>
              </div>
            </div>
          )}
          <Button
            variant="ghost"
            size="sm"
            disabled={isLoggingOut}
            onClick={handleLogout}
            aria-label="Cerrar sesión"
            className="max-sm:relative max-sm:px-1.5 max-sm:after:absolute max-sm:after:-inset-2"
          >
            <LogOutIcon data-icon="inline-start" />
            <span className="hidden sm:inline">Salir</span>
          </Button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        {/* Slim left sidebar of the section (pinned to viewport on scroll) */}
        {section && (
          <aside className="sticky top-14 hidden h-[calc(100vh-3.5rem)] w-52 shrink-0 flex-col justify-between overflow-y-auto border-r border-border bg-sidebar px-4 py-5 md:flex">
            <div className="flex flex-col gap-3">
              <p className="px-2 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
                {section.title}
              </p>
              <nav
                aria-label={section.navLabel}
                className="flex w-44 flex-col gap-1"
              >
                {items.map(({ icon: Icon, label, to, end }) => (
                  <NavLink key={to} to={to} end={end} className="nav-item">
                    {({ isActive }) => (
                      <>
                        <NavCord />
                        <Icon active={isActive} />
                        <span>{label}</span>
                        {badge(to)}
                      </>
                    )}
                  </NavLink>
                ))}
              </nav>
            </div>

            {/* Taped contextual Tip card */}
            <div className="relative mt-6 rounded-lg border border-border bg-paper-note px-3.5 pt-5 pb-3.5 text-xs text-foreground shadow-2xs">
              <TapeStrip className="pointer-events-none absolute -top-2 left-1/2 -translate-x-1/2 -rotate-2" />
              <p className="font-hand text-[20px] leading-5 font-bold text-maiz-ink">
                Tip rápido
              </p>
              <p className="mt-1.5 leading-relaxed text-foreground/85">
                {tipText}
              </p>
            </div>
          </aside>
        )}

        {/* Main workspace */}
        <main
          id="main-content"
          tabIndex={-1}
          className="min-w-0 flex-1 focus:outline-none"
        >
          {/* Mobile section sub-nav */}
          {section && (
            <div className="flex items-center gap-2 border-b border-border bg-sidebar px-4 py-1 md:hidden">
              {items.map(({ to, label, end }) => (
                <NavLink
                  key={to}
                  to={to}
                  end={end}
                  className={({ isActive }) =>
                    isActive
                      ? 'inline-flex min-h-11 items-center gap-1.5 rounded-md bg-monte-tint px-3 text-xs font-bold text-monte'
                      : 'inline-flex min-h-11 items-center gap-1.5 rounded-md px-3 text-xs font-medium text-muted-foreground'
                  }
                >
                  {label}
                  {badge(to)}
                </NavLink>
              ))}
            </div>
          )}
          <Outlet />
        </main>
      </div>
    </div>
  )
}
