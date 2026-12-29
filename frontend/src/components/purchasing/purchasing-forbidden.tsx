import { ChevronLeftIcon, ShieldAlertIcon } from 'lucide-react'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'

/** Shown to cashiers, who cannot see purchases or suppliers. */
export function PurchasingForbidden() {
  return (
    <div className="mx-auto max-w-2xl px-6 py-16 text-center">
      <div className="mx-auto flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <ShieldAlertIcon className="size-5" aria-hidden="true" />
      </div>
      <h1 className="mt-4 text-xl font-extrabold tracking-tight text-foreground">
        Sin acceso a compras
      </h1>
      <p className="mt-2 text-sm text-muted-foreground">
        Solo propietario, administrador o bodega pueden ver y registrar compras.
      </p>
      <div className="mt-6">
        <Button
          variant="outline"
          nativeButton={false}
          render={<Link to="/catalogo/productos" />}
        >
          <ChevronLeftIcon data-icon="inline-start" />
          Volver a productos
        </Button>
      </div>
    </div>
  )
}
