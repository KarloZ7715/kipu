import { Refine, useIsAuthenticated } from '@refinedev/core'
import routerProvider from '@refinedev/react-router'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { AuthSync } from '@/components/auth/auth-sync'
import { KipuToastProvider } from '@/components/brand/kipu-toasts'
import { AppShell } from '@/components/layout/app-shell'
import { DevicesPage } from '@/pages/business/devices-page'
import { NegocioRedirect } from '@/pages/business/negocio-redirect'
import { DiscountsPage } from '@/pages/business/discounts-page'
import { FiscalProfilePage } from '@/pages/business/fiscal-profile-page'
import { UsersPage } from '@/pages/business/users-page'
import { CashSessionReportPage } from '@/pages/cash/session-report-page'
import { CashSessionsPage } from '@/pages/cash/sessions-page'
import { ShiftPage } from '@/pages/cash/shift-page'
import { CategoriesPage } from '@/pages/catalog/categories-page'
import { ImportCatalogPage } from '@/pages/catalog/import-catalog-page'
import { ProductKardexPage } from '@/pages/catalog/product-kardex-page'
import { ProductsPage } from '@/pages/catalog/products-page'
import { HomeRedirect } from '@/pages/home-redirect'
import { StockAlertsPage } from '@/pages/inventory/stock-alerts-page'
import { StockCountPage } from '@/pages/inventory/stock-count-page'
import { LoginPage } from '@/pages/login'
import { PasswordSetupPage } from '@/pages/password-setup'
import { SellPage } from '@/pages/pos/sell-page'
import { NewPurchasePage } from '@/pages/purchasing/new-purchase-page'
import { PurchasesPage } from '@/pages/purchasing/purchases-page'
import { SuppliersPage } from '@/pages/purchasing/suppliers-page'
import { ProductsReportPage } from '@/pages/reports/products-page'
import { StockValueReportPage } from '@/pages/reports/stock-value-page'
import { ReportsSummaryPage } from '@/pages/reports/summary-page'
import { UnsoldReportPage } from '@/pages/reports/unsold-page'
import { SalesPage } from '@/pages/sales/sales-page'
import { authProvider } from '@/providers/auth-provider'
import { dataProvider } from '@/providers/data-provider'

// Refetching the session on reconnect would swap the page for the loading
// screen and drop whatever was being typed.
const REACT_QUERY_CONFIG = {
  defaultOptions: { queries: { refetchOnReconnect: false } },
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

// Only show the loading screen on the first check, never on background
// identity refreshes, so open dialogs and forms are not wiped.
function ProtectedShell() {
  const { data, isPending } = useIsAuthenticated()
  if (isPending) return <AuthLoading />
  if (!data?.authenticated) return <Navigate to="/login" replace />
  return <AppShell />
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
            {
              name: 'purchases',
              list: '/compras',
              create: '/compras/nueva',
            },
            {
              name: 'suppliers',
              list: '/compras/proveedores',
            },
          ]}
          options={{
            syncWithLocation: false,
            disableTelemetry: true,
            reactQuery: { clientConfig: REACT_QUERY_CONFIG },
          }}
        >
          <AuthSync />
          <Routes>
            <Route path="/login" element={<LoginRoute />} />
            <Route path="/crear-clave" element={<PasswordSetupPage />} />
            <Route element={<ProtectedShell />}>
              <Route index element={<HomeRedirect />} />
              <Route path="vender" element={<SellPage />} />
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
              <Route path="caja" element={<ShiftPage />} />
              <Route path="caja/ventas" element={<SalesPage />} />
              <Route path="caja/turnos" element={<CashSessionsPage />} />
              <Route
                path="caja/turnos/:sessionId"
                element={<CashSessionReportPage />}
              />
              <Route path="compras" element={<PurchasesPage />} />
              <Route path="compras/nueva" element={<NewPurchasePage />} />
              <Route path="compras/proveedores" element={<SuppliersPage />} />
              <Route
                path="inventario"
                element={<Navigate to="/inventario/alertas" replace />}
              />
              <Route path="inventario/alertas" element={<StockAlertsPage />} />
              <Route path="inventario/conteo" element={<StockCountPage />} />
              <Route path="negocio" element={<NegocioRedirect />} />
              <Route path="negocio/fiscal" element={<FiscalProfilePage />} />
              <Route
                path="negocio/perfil-fiscal"
                element={<Navigate to="/negocio/fiscal" replace />}
              />
              <Route path="negocio/usuarios" element={<UsersPage />} />
              <Route path="negocio/equipos" element={<DevicesPage />} />
              <Route path="negocio/descuentos" element={<DiscountsPage />} />
              <Route path="reportes" element={<ReportsSummaryPage />} />
              <Route
                path="reportes/productos"
                element={<ProductsReportPage />}
              />
              <Route path="reportes/sin-ventas" element={<UnsoldReportPage />} />
              <Route
                path="reportes/inventario"
                element={<StockValueReportPage />}
              />
            </Route>
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </Refine>
      </KipuToastProvider>
    </BrowserRouter>
  )
}
