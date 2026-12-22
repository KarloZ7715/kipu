import {
  Authenticated,
  Refine,
  useGetIdentity,
  useIsAuthenticated,
  useLogout,
} from '@refinedev/core'
import routerProvider from '@refinedev/react-router'
import { useState } from 'react'
import { BrowserRouter, Navigate, Outlet, Route, Routes } from 'react-router'
import { Button } from '@/components/ui/button'
import { LoginPage } from '@/pages/login'
import { authProvider, type Principal } from '@/providers/auth-provider'
import { dataProvider } from '@/providers/data-provider'

const roleLabels: Record<Principal['role'], string> = {
  owner: 'Propietario',
  admin: 'Administrador',
  cashier: 'Cajero',
  warehouse: 'Bodega',
}

function AuthLoading() {
  return (
    <main className="flex min-h-screen items-center justify-center bg-background p-6 text-sm text-muted-foreground">
      Verificando sesión...
    </main>
  )
}

// Keep LoginPage mounted while Refine refetches auth state after a failed
// login, so inline server errors are never wiped by a loading fallback.
function LoginRoute() {
  const { data } = useIsAuthenticated()
  if (data?.authenticated) {
    return <Navigate to="/" replace />
  }
  return <LoginPage />
}

function HomePage() {
  const { data: user } = useGetIdentity<Principal>()
  const { mutate: logout, isPending } = useLogout()
  const [logoutError, setLogoutError] = useState<string | null>(null)

  const handleLogout = () => {
    setLogoutError(null)
    logout(undefined, {
      onSuccess: (result) => {
        if (!result.success && result.error?.message) {
          setLogoutError(result.error.message)
        }
      },
      onError: () => {
        setLogoutError('No pudimos cerrar la sesión. Intenta de nuevo.')
      },
    })
  }

  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 bg-background p-6 text-foreground">
      <div className="space-y-1 text-center">
        <h1 className="text-2xl font-semibold tracking-tight">Kipu</h1>
        {user && (
          <p className="text-sm text-muted-foreground">
            {user.full_name} · {roleLabels[user.role]}
          </p>
        )}
      </div>
      <div className="flex items-center gap-2">
        <Button variant="outline" disabled>
          POS próximamente
        </Button>
        <Button
          variant="secondary"
          disabled={isPending}
          onClick={handleLogout}
        >
          {isPending ? 'Cerrando sesión...' : 'Cerrar sesión'}
        </Button>
      </div>
      {logoutError && (
        <p role="alert" className="text-sm text-destructive">
          {logoutError}
        </p>
      )}
    </main>
  )
}

export default function App() {
  return (
    <BrowserRouter>
      <Refine
        authProvider={authProvider}
        dataProvider={dataProvider}
        routerProvider={routerProvider}
        options={{
          syncWithLocation: true,
          disableTelemetry: true,
        }}
      >
        <Routes>
          <Route path="/login" element={<LoginRoute />} />
          <Route
            element={
              <Authenticated
                key="protected-routes"
                fallback={<Navigate to="/login" replace />}
                loading={<AuthLoading />}
              >
                <Outlet />
              </Authenticated>
            }
          >
            <Route index element={<HomePage />} />
          </Route>
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </Refine>
    </BrowserRouter>
  )
}
