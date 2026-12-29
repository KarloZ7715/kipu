import { Combobox } from '@base-ui/react/combobox'
import { useQuery } from '@tanstack/react-query'
import { SearchIcon } from 'lucide-react'
import { type Ref, useImperativeHandle, useRef, useState } from 'react'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import type { LookupResult } from '@/providers/data-provider'
import { searchCatalog } from '@/providers/purchasing-provider'

export type ProductSearchHandle = { focus: () => void; close: () => void }

type Group = { id: string; name: string; items: LookupResult[] }

function groupByProduct(results: LookupResult[]): Group[] {
  const groups = new Map<string, Group>()
  for (const result of results) {
    const group = groups.get(result.product_id) ?? {
      id: result.product_id,
      name: result.product_name,
      items: [],
    }
    group.items.push(result)
    groups.set(result.product_id, group)
  }
  return [...groups.values()]
}

export function ProductSearch({
  ref,
  onPick,
  label = 'Agregar producto por nombre o código de barras',
  placeholder = 'Agregar producto por nombre o código…',
}: {
  label?: string
  placeholder?: string
  ref: Ref<ProductSearchHandle>
  onPick: (result: LookupResult) => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const typed = query.trim()
  const search = useDebouncedValue(typed, 150)

  useImperativeHandle(ref, () => ({
    focus: () => inputRef.current?.focus(),
    close: () => setOpen(false),
  }))

  const { data, isError, fetchStatus } = useQuery({
    queryKey: ['catalog-search', search],
    queryFn: ({ signal }) => searchCatalog(search, signal),
    enabled: Boolean(search),
    // Results of an older term must never be one Enter away from being added.
    placeholderData: undefined,
    retry: false,
  })
  const current = typed && typed === search ? data : undefined
  const groups = groupByProduct(current ?? [])

  return (
    <Combobox.Root
      items={groups}
      filter={null}
      autoHighlight
      value={null}
      open={open && Boolean(typed)}
      onOpenChange={setOpen}
      inputValue={query}
      onInputValueChange={(next, details) => {
        if (
          details.reason === 'input-change' ||
          details.reason === 'input-clear'
        ) {
          setQuery(next)
        }
      }}
      onValueChange={(next: LookupResult | null) => {
        if (!next) return
        setQuery('')
        setOpen(false)
        onPick(next)
      }}
      itemToStringLabel={(r: LookupResult) => r.product_name}
    >
      <div className="relative min-w-0 flex-1 basis-64">
        <SearchIcon
          aria-hidden="true"
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
        />
        <Combobox.Input
          ref={inputRef}
          aria-label={label}
          placeholder={placeholder}
          autoComplete="off"
          spellCheck={false}
          className="h-11 w-full rounded-lg border border-input bg-card pr-12 pl-9 text-base outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 md:text-sm"
        />
        <kbd
          aria-hidden="true"
          className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
        >
          F2
        </kbd>
      </div>
      <Combobox.Portal>
        <Combobox.Positioner sideOffset={4} className="isolate z-50">
          <Combobox.Popup className="w-(--anchor-width) rounded-lg bg-popover p-1 text-sm shadow-md ring-1 ring-foreground/10">
            <Combobox.Empty className="px-2 py-2 text-muted-foreground empty:hidden">
              {isError
                ? 'No pudimos buscar. Intenta de nuevo.'
                : current
                  ? 'No hay productos con ese nombre o código.'
                  : fetchStatus === 'paused'
                    ? 'Sin conexión. No podemos buscar productos ahora.'
                    : 'Buscando…'}
            </Combobox.Empty>
            <Combobox.List className="max-h-[min(22rem,var(--available-height))] overflow-y-auto overscroll-contain">
              {(group: Group) => (
                <Combobox.Group key={group.id} items={group.items}>
                  <Combobox.GroupLabel className="px-2 pt-2 pb-1 font-semibold">
                    {group.name}
                  </Combobox.GroupLabel>
                  <Combobox.Collection>
                    {(r: LookupResult) => (
                      <Combobox.Item
                        key={r.presentation_id}
                        value={r}
                        className="flex min-h-11 cursor-default items-center justify-between gap-3 rounded-md pr-2 pl-4 data-highlighted:bg-monte-tint"
                      >
                        <span>{r.presentation_name}</span>
                        {r.barcode && (
                          <span className="font-mono text-xs text-muted-foreground">
                            {r.barcode}
                          </span>
                        )}
                      </Combobox.Item>
                    )}
                  </Combobox.Collection>
                </Combobox.Group>
              )}
            </Combobox.List>
          </Combobox.Popup>
        </Combobox.Positioner>
      </Combobox.Portal>
    </Combobox.Root>
  )
}
