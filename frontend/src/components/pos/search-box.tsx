import { SearchIcon } from 'lucide-react'
import { type KeyboardEvent, type Ref, useId, useState } from 'react'
import { Input } from '@/components/ui/input'
import { formatCop } from '@/lib/money'
import type { CatalogIndex, CatalogItem } from '@/lib/pos-catalog-db'
import { cn } from 'cn'

/**
 * Finds products in the local catalog. Enter takes an exact barcode before a
 * name, and does nothing on an empty field, so a scanner that sends it twice
 * adds nothing.
 */
export function SearchBox({
  ref,
  query,
  onQueryChange,
  index,
  onPick,
  onCode,
  onNoMatch,
  desktop,
}: {
  ref: Ref<HTMLInputElement>
  query: string
  onQueryChange: (query: string) => void
  index: CatalogIndex
  onPick: (item: CatalogItem) => void
  /** Text that looks like a barcode the local catalog lacks. */
  onCode: (code: string) => void
  onNoMatch: (query: string) => void
  desktop: boolean
}) {
  const listId = useId()
  const [highlight, setHighlight] = useState(0)
  const [focused, setFocused] = useState(false)
  const results = index.search(query)
  const open = focused && results.length > 0
  const active = results[highlight] ? highlight : 0

  const submit = () => {
    const value = query.trim()
    if (!value) return
    const exact = index.byBarcode.get(value)
    const code = !/\s/.test(value) && /\d{4}/.test(value)
    if (exact) onPick(exact)
    else if (code && /^\d{6,}$/.test(value)) onCode(value)
    else if (results.length > 0) onPick(results[active])
    else if (code) onCode(value)
    else {
      onNoMatch(value)
      return
    }
    onQueryChange('')
  }

  const handleKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Enter') {
      event.preventDefault()
      if (!event.repeat) submit()
    } else if (
      results.length > 0 &&
      (event.key === 'ArrowDown' || event.key === 'ArrowUp')
    ) {
      event.preventDefault()
      const step = event.key === 'ArrowDown' ? 1 : -1
      setHighlight((active + step + results.length) % results.length)
    }
  }

  return (
    <div className="relative">
      <SearchIcon
        aria-hidden="true"
        className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
      />
      <Input
        ref={ref}
        role="combobox"
        aria-expanded={open}
        aria-controls={listId}
        aria-activedescendant={
          open ? `${listId}-${active}` : undefined
        }
        aria-label="Buscar producto o código"
        placeholder={
          desktop ? 'Buscar producto o código (F2)' : 'Buscar o escanear'
        }
        autoComplete="off"
        autoFocus={desktop}
        value={query}
        onChange={(e) => {
          setHighlight(0)
          onQueryChange(e.target.value)
        }}
        onKeyDown={handleKeyDown}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        className="h-12 bg-card pl-9 text-base"
      />
      <ul
        id={listId}
        role="listbox"
        hidden={!open}
        // Before the field loses focus, on an option or the scrollbar.
        onMouseDown={(e) => e.preventDefault()}
        className="absolute inset-x-0 top-full z-20 mt-1 max-h-80 overflow-y-auto rounded-lg border border-border bg-popover py-1 shadow-lg"
      >
        {results.map((item, i) => (
          <li
            key={item.presentation_id}
            id={`${listId}-${i}`}
            role="option"
            aria-selected={i === active}
            onClick={() => {
              onPick(item)
              onQueryChange('')
            }}
            className={cn(
              'flex min-h-11 cursor-pointer items-center justify-between gap-3 px-3 py-1.5 text-sm',
              i === active && 'bg-monte-tint',
            )}
          >
            <span className="min-w-0 break-words">
              <strong className="font-semibold">{item.product_name}</strong>{' '}
              <span className="text-muted-foreground">
                {item.presentation_name}
              </span>
            </span>
            <span className="shrink-0 tabular-nums">
              {formatCop(item.sale_price_cents)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}
