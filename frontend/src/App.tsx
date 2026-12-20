import { Refine } from '@refinedev/core'
import routerProvider from '@refinedev/react-router'
import { BrowserRouter, Route, Routes } from 'react-router'
import { Button } from '@/components/ui/button'
import { dataProvider } from '@/providers/data-provider'

function HomePage() {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 bg-background p-6 text-foreground">
      <h1 className="text-2xl font-semibold tracking-tight">Kipu</h1>
      <p className="text-sm text-muted-foreground">
        Frontend foundation ready.
      </p>
      <Button variant="outline" disabled>
        POS coming soon
      </Button>
    </main>
  )
}

export default function App() {
  return (
    <BrowserRouter>
      <Refine
        dataProvider={dataProvider}
        routerProvider={routerProvider}
        options={{
          syncWithLocation: true,
          disableTelemetry: true,
        }}
      >
        <Routes>
          <Route index element={<HomePage />} />
        </Routes>
      </Refine>
    </BrowserRouter>
  )
}
