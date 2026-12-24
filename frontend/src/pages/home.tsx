import { useGetIdentity } from '@refinedev/core'
import { ArrowRightIcon } from 'lucide-react'
import { useEffect } from 'react'
import { Link } from 'react-router'
import { DrawerCabinetIcon, ShelfIcon } from '@/components/brand/kipu-svgs'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import type { Principal } from '@/providers/auth-provider'

export function HomePage() {
  const { data: user } = useGetIdentity<Principal>()

  useEffect(() => {
    document.title = 'Inicio · Kipu'
  }, [])

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6 px-6 py-8">
      <div className="flex flex-col gap-1">
        <h1 className="text-2xl font-bold tracking-tight text-foreground">
          {user ? `Hola, ${user.full_name}` : 'Bienvenido a Kipu'}
        </h1>
        <p className="text-sm text-muted-foreground">
          Vista temporal de inicio para pruebas de navegación. Accede al
          catálogo para gestionar productos, presentaciones y categorías.
        </p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <Card className="border-border bg-card">
          <CardHeader>
            <div className="flex items-center gap-2.5">
              <ShelfIcon active />
              <CardTitle className="text-base">Productos</CardTitle>
            </div>
            <CardDescription>
              Consulta y edita precios en COP, presentaciones por factor de
              conversión, códigos de barras e impuestos DIAN.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button
              render={<Link to="/catalogo/productos" />}
              nativeButton={false}
            >
              Abrir productos
              <ArrowRightIcon data-icon="inline-end" />
            </Button>
          </CardContent>
        </Card>

        <Card className="border-border bg-card">
          <CardHeader>
            <div className="flex items-center gap-2.5">
              <DrawerCabinetIcon active />
              <CardTitle className="text-base">Categorías</CardTitle>
            </div>
            <CardDescription>
              Organiza tus productos por grupo comercial y revisa cuántos
              artículos tiene cada categoría.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button
              variant="outline"
              render={<Link to="/catalogo/categorias" />}
              nativeButton={false}
            >
              Abrir categorías
              <ArrowRightIcon data-icon="inline-end" />
            </Button>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
