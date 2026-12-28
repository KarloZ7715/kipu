import { Authenticated, Refine, useIsAuthenticated } from '@refinedev/core'
import routerProvider from '@refinedev/react-router'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { KipuToastProvider } from '@/components/brand/kipu-toasts'
import { AppShell } from '@/components/layout/app-shell'
import { FiscalProfilePage } from '@/pages/business/fiscal-profile-page'
import { UsersPage } from '@/pages/business/users-page'
import { CategoriesPage } from '@/pages/catalog/categories-page'
import { ImportCatalogPage } from '@/pages/catalog/import-catalog-page'
import { ProductKardexPage } from '@/pages/catalog/product-kardex-page'
import { ProductsPage } from '@/pages/catalog/products-page'
import { HomePage } from '@/pages/home'
import { LoginPage } from '@/pages/login'
import { PasswordSetupPage } from '@/pages/password-setup'
import { authProvider } from '@/providers/auth-provider'
import { dataProvider } from '@/providers/data-provider'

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

export default function App() {
  return (
    <BrowserRouter>
      <KipuToastProvider>
        <Refine
          authProvider={authProvider}
          dataProvider={dataProvider}
          routerProvider={routerProvider}
          resources={[
            {
              name: 'products',
              list: '/catalogo/productos',
            },
            {
              name: 'categories',
              list: '/catalogo/categorias',
            },
          ]}
          options={{
            syncWithLocation: false,
            disableTelemetry: true,
          }}
        >
          <Routes>
            <Route path="/login" element={<LoginRoute />} />
            <Route path="/crear-clave" element={<PasswordSetupPage />} />
            <Route
              element={
                <Authenticated
                  key="protected-routes"
                  fallback={<Navigate to="/login" replace />}
                  loading={<AuthLoading />}
                >
                  <AppShell />
                </Authenticated>
              }
            >
              <Route index element={<HomePage />} />
              <Route
                path="catalogo"
                element={<Navigate to="/catalogo/productos" replace />}
              />
              <Route path="catalogo/productos" element={<ProductsPage />} />
              <Route
                path="catalogo/productos/:productId/kardex"
                element={<ProductKardexPage />}
              />
              <Route path="catalogo/importar" element={<ImportCatalogPage />} />
              <Route path="catalogo/categorias" element={<CategoriesPage />} />
              <Route
                path="negocio/perfil-fiscal"
                element={<FiscalProfilePage />}
              />
              <Route path="negocio/usuarios" element={<UsersPage />} />
            </Route>
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </Refine>
      </KipuToastProvider>
    </BrowserRouter>
  )
}
