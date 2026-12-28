import { useGetIdentity, useLogout } from '@refinedev/core'
import { useQueryClient } from '@tanstack/react-query'
import { LogOutIcon } from 'lucide-react'
import { Link, NavLink, Outlet, useLocation } from 'react-router'
import {
  DrawerCabinetIcon,
  KipuLogo,
  NavCord,
  ShelfIcon,
  TapeStrip,
} from '@/components/brand/kipu-svgs'
import { Button } from '@/components/ui/button'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { ROLE_LABELS } from '@/lib/roles'
import type { Principal } from '@/providers/auth-provider'

const CATALOG_ITEMS = [
  { to: '/catalogo/productos', label: 'Productos', icon: ShelfIcon },
  { to: '/catalogo/categorias', label: 'Categorías', icon: DrawerCabinetIcon },
] as const

export function AppShell() {
  const { pathname } = useLocation()
  const { data: user } = useGetIdentity<Principal>()
  const { mutate: logout, isPending: isLoggingOut } = useLogout()
  const queryClient = useQueryClient()
  const { showError } = useKipuToast()

  const handleLogout = () => {
    logout(undefined, {
      onSuccess: (result) => {
        if (result.success) {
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
  const isKardexRoute = pathname.endsWith('/kardex')
  const isReadOnly = user?.role === 'cashier' || user?.role === 'warehouse'

  const tipText = isKardexRoute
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
      <header className="sticky top-0 z-30 flex h-14 items-center justify-between border-b border-border bg-card/95 px-3 sm:px-5 backdrop-blur-xs">
        <div className="flex items-center gap-3 sm:gap-8">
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
            aria-label="Principal"
            className="flex items-center gap-3 sm:gap-6"
          >
            <NavLink to="/" end className="top-link">
              Inicio
              <svg
                aria-hidden="true"
                viewBox="0 0 64 8"
                preserveAspectRatio="none"
              >
                <path pathLength={1} d="M2 5 C16 2 34 3 62 3.5" />
              </svg>
            </NavLink>
            <Link
              to="/catalogo/productos"
              className="top-link"
              aria-current={isCatalogSection ? 'page' : undefined}
            >
              Catálogo
              <svg
                aria-hidden="true"
                viewBox="0 0 64 8"
                preserveAspectRatio="none"
              >
                <path pathLength={1} d="M2 5 C16 2 34 3 62 3.5" />
              </svg>
            </Link>
            {user?.role === 'owner' && (
              <NavLink to="/negocio/perfil-fiscal" className="top-link">
                Negocio
                <svg
                  aria-hidden="true"
                  viewBox="0 0 64 8"
                  preserveAspectRatio="none"
                >
                  <path pathLength={1} d="M2 5 C16 2 34 3 62 3.5" />
                </svg>
              </NavLink>
            )}
            {(user?.role === 'owner' || user?.role === 'admin') && (
              <NavLink to="/negocio/usuarios" className="top-link">
                Usuarios
                <svg
                  aria-hidden="true"
                  viewBox="0 0 64 8"
                  preserveAspectRatio="none"
                >
                  <path pathLength={1} d="M2 5 C16 2 34 3 62 3.5" />
                </svg>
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
          >
            <LogOutIcon data-icon="inline-start" />
            <span className="hidden sm:inline">Salir</span>
          </Button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        {/* Slim Left Sidebar for Catalog (pinned to viewport on scroll) */}
        {isCatalogSection && (
          <aside className="sticky top-14 hidden h-[calc(100vh-3.5rem)] w-52 shrink-0 flex-col justify-between overflow-y-auto border-r border-border bg-sidebar px-4 py-5 md:flex">
            <div className="flex flex-col gap-3">
              <p className="px-2 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
                Catálogo
              </p>
              <nav
                aria-label="Secciones del catálogo"
                className="flex w-44 flex-col gap-1"
              >
                {CATALOG_ITEMS.map(({ to, label, icon: Icon }) => (
                  <NavLink key={to} to={to} className="nav-item">
                    {({ isActive }) => (
                      <>
                        <NavCord />
                        <Icon active={isActive} />
                        <span>{label}</span>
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
          {/* Mobile catalog sub-nav */}
          {isCatalogSection && (
            <div className="flex items-center gap-2 border-b border-border bg-sidebar px-4 py-2 md:hidden">
              {CATALOG_ITEMS.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) =>
                    isActive
                      ? 'rounded-md bg-monte-tint px-3 py-1.5 text-xs font-bold text-monte'
                      : 'rounded-md px-3 py-1.5 text-xs font-medium text-muted-foreground'
                  }
                >
                  {item.label}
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
