import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery } from '@tanstack/react-query'
import { PencilIcon, PlusIcon, SearchIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { RowRope } from '@/components/brand/row-rope'
import {
  EmptySuppliersIllustration,
  NoMatchSuppliersIllustration,
} from '@/components/purchasing/purchasing-illustrations'
import { PurchasingForbidden } from '@/components/purchasing/purchasing-forbidden'
import {
  SupplierFormDialog,
  type SupplierDialogState,
} from '@/components/purchasing/supplier-form-dialog'
import { ListSkeleton } from '@/components/purchasing/list-states'
import { Pager } from '@/components/purchasing/pager'
import { LoadError } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useElementWidth } from '@/hooks/use-element-width'
import { useUrlFilters } from '@/hooks/use-url-filters'
import { formatNit } from '@/lib/purchase-draft'
import type { Principal } from '@/providers/auth-provider'
import { listSuppliers, type Supplier } from '@/providers/purchasing-provider'

const PAGE_SIZE = 50
const STATUSES = [
  { value: 'activos', label: 'Activos', active: true },
  { value: 'inactivos', label: 'Inactivos', active: false },
  { value: 'todos', label: 'Todos', active: undefined },
] as const

export function SuppliersPage() {
  const { data: user } = useGetIdentity<Principal>()
  useEffect(() => {
    document.title = 'Proveedores · Compras · Kipu'
  }, [])
  if (!user) return null
  if (user.role === 'cashier') return <PurchasingForbidden />
  return (
    <Suppliers canEdit={user.role === 'owner' || user.role === 'admin'} />
  )
}

function Suppliers({ canEdit }: { canEdit: boolean }) {
  const { params, page, update, search, input, setInput } = useUrlFilters('q')
  const { mutate: checkError } = useOnError()
  const status =
    STATUSES.find((s) => s.value === params.get('estado')) ?? STATUSES[0]
  const [dialog, setDialog] = useState<SupplierDialogState>({ open: false })
  const [tableRef, tableWidth] = useElementWidth<HTMLTableElement>()

  const { data, isPending, isError, error, refetch } = useQuery({
    queryKey: ['suppliers', search, status.value, page],
    queryFn: () =>
      listSuppliers({
        search,
        active: status.active,
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      }),
    retry: false,
  })
  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])

  const items = data?.items ?? []
  const filtered = Boolean(search) || status.value !== 'activos'
  const open = (supplier: Supplier) =>
    setDialog({ open: true, supplierId: supplier.id })
  const create = () => setDialog({ open: true, supplierId: null })
  const selectedId = dialog.open ? dialog.supplierId : null

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 px-4 py-6 sm:px-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-extrabold tracking-tight text-foreground">
          Proveedores
        </h1>
        {canEdit ? (
          <Button onClick={create} className="h-10 max-md:h-11">
            <PlusIcon data-icon="inline-start" />
            Nuevo proveedor
          </Button>
        ) : (
          <Badge variant="outline" className="text-xs">
            Modo consulta
          </Badge>
        )}
      </div>

      <search className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-card p-3 shadow-2xs">
        <div className="relative min-w-0 flex-1 basis-60 sm:max-w-md">
          <SearchIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            name="q"
            aria-label="Buscar proveedor por nombre o NIT"
            placeholder="Buscar por nombre o NIT…"
            autoComplete="off"
            spellCheck={false}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            className="h-10 pl-9 max-md:h-11"
          />
        </div>
        <ToggleGroup
          aria-label="Filtrar por estado"
          value={[status.value]}
          onValueChange={(values) => {
            const next = values[0]
            if (next) {
              update({
                estado: next === 'activos' ? null : next,
                page: null,
              })
            }
          }}
          spacing={1}
        >
          {STATUSES.map((s) => (
            <ToggleGroupItem key={s.value} value={s.value} className="h-10 max-md:h-11">
              {s.label}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </search>

      <div className="overflow-hidden rounded-xl border border-border bg-card shadow-2xs">
        {isError ? (
          <LoadError
            title="No pudimos cargar los proveedores"
            onRetry={() => refetch()}
          />
        ) : isPending ? (
          <ListSkeleton />
        ) : items.length === 0 ? (
          <div className="kx-blank">
            {filtered || page > 1 ? (
              <>
                <NoMatchSuppliersIllustration />
                <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-balance text-foreground">
                  {!search && status.value === 'inactivos'
                    ? 'No hay proveedores inactivos'
                    : 'No encontramos ese proveedor'}
                </h2>
                <p className="mt-1 max-w-[42ch] text-sm text-muted-foreground">
                  {!search && status.value === 'inactivos'
                    ? 'Prueba con otro estado.'
                    : 'Prueba con otro nombre, NIT o estado.'}
                </p>
                <Button
                  variant="outline"
                  size="lg"
                  className="mt-4"
                  onClick={() => {
                    setInput('')
                    update({ q: null, estado: null, page: null })
                  }}
                >
                  Limpiar filtros
                </Button>
              </>
            ) : (
              <>
                <EmptySuppliersIllustration />
                <h2 className="mt-3.5 font-hand text-[31px] leading-[34px] font-bold text-monte">
                  Aún no hay proveedores
                </h2>
                <p className="mt-1 max-w-[46ch] text-sm text-muted-foreground">
                  Guarda aquí a quién le compras, con su NIT y su teléfono.
                </p>
                {canEdit ? (
                  <Button size="lg" className="mt-4" onClick={create}>
                    Crear proveedor
                  </Button>
                ) : (
                  <p className="mt-2 text-sm text-muted-foreground">
                    Pídele al propietario o administrador que los agregue.
                  </p>
                )}
              </>
            )}
          </div>
        ) : (
          <>
            <div className="hidden overflow-x-auto md:block">
              <table
                ref={tableRef}
                className="w-full border-separate border-spacing-0 text-sm"
              >
                <caption className="sr-only">Proveedores</caption>
                <thead>
                  <tr className="bg-background/60 text-left text-xs font-semibold text-muted-foreground">
                    {['Proveedor', 'NIT', 'Contacto', 'Teléfono'].map((h) => (
                      <th
                        key={h}
                        scope="col"
                        className="border-b border-border px-4 py-2.5"
                      >
                        {h}
                      </th>
                    ))}
                    {canEdit && (
                      <th scope="col" className="w-14 border-b border-border">
                        <span className="sr-only">Acciones</span>
                      </th>
                    )}
                  </tr>
                </thead>
                <tbody>
                  {items.map((s) => (
                    <tr
                      key={s.id}
                      className="k-row cursor-pointer"
                      data-selected={selectedId === s.id || undefined}
                      onClick={() => open(s)}
                    >
                      <td className="relative h-[53px] border-b border-border/60 px-4">
                        <RowRope w={tableWidth} h={53} />
                        <span className="flex items-center gap-2">
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              open(s)
                            }}
                            className="min-w-0 truncate text-left font-semibold focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
                          >
                            {s.name}
                          </button>
                          {!s.is_active && (
                            <Badge variant="secondary">Inactivo</Badge>
                          )}
                        </span>
                      </td>
                      <td className="border-b border-border/60 px-4 font-mono text-[13px] whitespace-nowrap">
                        {s.nit ? formatNit(s.nit) : ''}
                      </td>
                      <td className="border-b border-border/60 px-4">
                        {s.contact_name}
                      </td>
                      <td className="border-b border-border/60 px-4 tabular-nums">
                        {s.phone}
                      </td>
                      {canEdit && (
                        <td className="border-b border-border/60 pr-3 text-right">
                          <Button
                            variant="ghost"
                            size="icon-lg"
                            aria-label={`Editar ${s.name}`}
                            onClick={(e) => {
                              e.stopPropagation()
                              open(s)
                            }}
                          >
                            <PencilIcon />
                          </Button>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <ul className="divide-y divide-border md:hidden">
              {items.map((s) => (
                <li key={s.id}>
                  <button
                    type="button"
                    onClick={() => open(s)}
                    className="flex w-full flex-col gap-0.5 px-4 py-3 text-left active:bg-background"
                  >
                    <span className="flex w-full items-center justify-between gap-2">
                      <span className="min-w-0 font-semibold break-words">
                        {s.name}
                      </span>
                      {!s.is_active && (
                        <Badge variant="secondary">Inactivo</Badge>
                      )}
                    </span>
                    {s.nit && (
                      <span className="font-mono text-xs text-muted-foreground">
                        {formatNit(s.nit)}
                      </span>
                    )}
                    {s.phone && (
                      <span className="text-xs text-muted-foreground tabular-nums">
                        {s.phone}
                      </span>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          </>
        )}
        <Pager
          page={page}
          total={data?.total ?? 0}
          pageSize={PAGE_SIZE}
          onPageChange={(next) =>
            update({ page: next > 1 ? String(next) : null })
          }
        />
      </div>

      <SupplierFormDialog
        state={dialog}
        readOnly={!canEdit}
        onClose={() => setDialog({ open: false })}
      />
    </div>
  )
}
