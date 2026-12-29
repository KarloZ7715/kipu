import { Combobox } from '@base-ui/react/combobox'
import { useQuery } from '@tanstack/react-query'
import { PlusIcon, XIcon } from 'lucide-react'
import { useState } from 'react'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { formatNit } from '@/lib/purchase-draft'
import { cn } from '@/lib/utils'
import { listSuppliers, type Supplier } from '@/providers/purchasing-provider'

export type SupplierChoice = Pick<Supplier, 'id' | 'name'>

/** Searches suppliers on the server. Null means none is chosen. */
export function SupplierCombobox({
  id,
  value,
  onChange,
  activeOnly = false,
  placeholder,
  invalid,
  describedBy,
  onCreate,
  className,
}: {
  id: string
  value: SupplierChoice | null
  onChange: (supplier: SupplierChoice | null) => void
  activeOnly?: boolean
  placeholder: string
  invalid?: boolean
  describedBy?: string
  /** Offers to create a supplier with the typed name. */
  onCreate?: (name: string) => void
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const search = useDebouncedValue(query.trim(), 200)
  const { data, isError } = useQuery({
    queryKey: ['suppliers', 'combobox', activeOnly, search],
    queryFn: () =>
      listSuppliers({
        search,
        active: activeOnly ? true : undefined,
        limit: 50,
      }),
    enabled: open,
    retry: false,
  })
  const items: SupplierChoice[] = data?.items ?? []

  return (
    <Combobox.Root
      items={items}
      filter={null}
      autoHighlight
      value={value}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setQuery('')
      }}
      inputValue={open ? query : (value?.name ?? '')}
      onInputValueChange={(next, details) => {
        if (details.reason === 'input-change') setQuery(next)
        if (details.reason === 'input-clear') setQuery('')
      }}
      onValueChange={(next) => onChange(next)}
      itemToStringLabel={(s: SupplierChoice) => s.name}
      isItemEqualToValue={(a: SupplierChoice, b: SupplierChoice) =>
        a.id === b.id
      }
    >
      <div className={cn('relative', className)}>
        <Combobox.Input
          id={id}
          placeholder={placeholder}
          aria-invalid={invalid}
          aria-describedby={describedBy}
          autoComplete="off"
          className="h-10 w-full rounded-lg border border-input bg-card pr-10 pl-3 text-base outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 aria-invalid:border-destructive md:text-sm"
        />
        {value && (
          <Combobox.Clear
            aria-label="Quitar proveedor"
            className="absolute top-0 right-0 flex size-10 items-center justify-center text-muted-foreground hover:text-foreground"
          >
            <XIcon className="size-4" />
          </Combobox.Clear>
        )}
      </div>
      <Combobox.Portal>
        <Combobox.Positioner sideOffset={4} className="isolate z-50">
          <Combobox.Popup className="w-(--anchor-width) min-w-60 rounded-lg bg-popover p-1 text-sm shadow-md ring-1 ring-foreground/10">
            <Combobox.Empty className="px-2 py-2 text-muted-foreground empty:hidden">
              {isError
                ? 'No pudimos cargar los proveedores.'
                : data
                  ? 'No hay proveedores con ese nombre.'
                  : 'Buscando…'}
            </Combobox.Empty>
            <Combobox.List className="max-h-[min(18rem,var(--available-height))] overflow-y-auto overscroll-contain">
              {(s: Supplier) => (
                <Combobox.Item
                  key={s.id}
                  value={s}
                  className="flex min-h-11 cursor-default flex-col justify-center rounded-md px-2 py-1 data-highlighted:bg-monte-tint"
                >
                  <span className="font-medium">{s.name}</span>
                  {s.nit && (
                    <span className="font-mono text-xs text-muted-foreground">
                      {formatNit(s.nit)}
                    </span>
                  )}
                </Combobox.Item>
              )}
            </Combobox.List>
            {onCreate && (
              <button
                type="button"
                onClick={() => {
                  setOpen(false)
                  onCreate(query.trim())
                  setQuery('')
                }}
                className="flex min-h-11 w-full items-center gap-2 rounded-md border-t border-border px-2 text-left font-semibold text-monte hover:bg-monte-tint"
              >
                <PlusIcon className="size-4" aria-hidden="true" />
                Crear proveedor
              </button>
            )}
          </Combobox.Popup>
        </Combobox.Positioner>
      </Combobox.Portal>
    </Combobox.Root>
  )
}
