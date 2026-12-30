import { useQuery } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { cn } from 'cn'
import { useId, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { formatShortDate, todayInColombia } from '@/lib/dates'
import { batchDaysLeft, expiryDayCopy } from '@/lib/lots'
import { getBaseUnitShortLabel, parseDecimalToMilli } from '@/lib/money'
import { lineName, parseSaleQuantity, type PricedLine } from '@/lib/pos-cart'
import type { PosCartLine } from '@/lib/pos-cart-store'
import {
  baseQtyMilli,
  lotQuantityRaw,
  lotSummary,
  splitLots,
} from '@/lib/pos-lots'
import { formatMilli } from '@/lib/stock'
import { getPosAvailability } from '@/providers/pos-provider'

type LotPickerProps = {
  priced: PricedLine
  sessionId: string
  isManager: boolean
  onPicks: (picks: PosCartLine['picks']) => void
  onWriteOff: (productId: string) => void
  onDone: () => void
  /** The line already says its stock expired and offers the way out. */
  expiredNoted?: boolean
}

/** Mounted only while open, so scanning never asks for lots. */
function LotPickerFields({
  priced,
  sessionId,
  isManager,
  onPicks,
  onWriteOff,
  onDone,
  expiredNoted,
}: LotPickerProps) {
  const { line, item } = priced
  const name = useId()
  const [manual, setManual] = useState(Boolean(line.picks))
  const [typed, setTyped] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      (line.picks ?? []).map((p) => [p.batchId, p.quantityRaw]),
    ),
  )
  const { data, isError, refetch } = useQuery({
    queryKey: ['pos-availability', sessionId, line.productId],
    queryFn: () => getPosAvailability(sessionId, [line.productId]),
    retry: false,
    staleTime: 0,
    gcTime: 0,
  })
  const found = data?.[0]
  const lots = found?.lots ?? []
  const unit = item ? getBaseUnitShortLabel(item.base_unit) : ''
  const required = item
    ? baseQtyMilli(
        parseSaleQuantity(line.quantityRaw),
        item.conversion_factor,
      )
    : null
  const entries = lots.map((lot) => ({
    batchId: lot.batch_id,
    lotCode: lot.lot_code,
    raw: typed[lot.batch_id] ?? '',
    availableMilli: parseDecimalToMilli(lot.quantity) ?? 0n,
  }))
  const split = splitLots(entries, required ?? 0n)
  const expired = parseDecimalToMilli(found?.expired_quantity ?? '0') ?? 0n
  const today = todayInColombia()

  // A split being typed is only changed by hand or by filling an empty lot.
  const splitting = manual && Object.values(typed).some((raw) => raw.trim())

  const apply = () => {
    if (!split.picks) return
    onPicks(split.picks)
    onDone()
  }

  const choose = (entry: (typeof entries)[number]) => {
    if (required === null) return
    if (!splitting && entry.availableMilli >= required) {
      onPicks([
        {
          batchId: entry.batchId,
          lotCode: entry.lotCode,
          quantityRaw: lotQuantityRaw(required),
        },
      ])
      onDone()
      return
    }
    // Take what this lot has and ask for the rest.
    setManual(true)
    if (entry.raw.trim()) return
    const left = required - split.assignedMilli
    const take = left < entry.availableMilli ? left : entry.availableMilli
    if (take > 0n) {
      setTyped({ ...typed, [entry.batchId]: lotQuantityRaw(take) })
    }
  }

  const radio = (checked: boolean, label: string, onSelect: () => void) => (
    <label className="flex min-h-9 cursor-pointer items-center gap-2 max-lg:min-h-11">
      <input
        type="radio"
        name={name}
        checked={checked}
        onChange={onSelect}
        className="size-4 accent-monte"
      />
      {label}
    </label>
  )

  return (
    <div className="flex w-full flex-col gap-2 text-sm">
      <fieldset>
        <legend className="sr-only">Cómo elegir el lote</legend>
        {radio(!manual, 'Lote auto (recomendado)', () => {
          setManual(false)
          if (line.picks) onPicks(null)
        })}
        {radio(manual, 'Elegir lote manualmente', () => setManual(true))}
      </fieldset>
      {isError ? (
        <div role="alert" className="flex items-center justify-between gap-2">
          <p>No pudimos cargar los lotes.</p>
          <Button
            type="button"
            variant="outline"
            className="h-9"
            onClick={() => void refetch()}
          >
            Reintentar
          </Button>
        </div>
      ) : !data ? (
        <Skeleton className="h-16 w-full" aria-busy="true" />
      ) : lots.length === 0 ? (
        expired > 0n && !expiredNoted ? (
          <div className="flex flex-col items-start gap-2">
            <p className="font-semibold text-destructive">
              Hay {formatMilli(expired)} {unit}, pero están vencidas.
              {!isManager && ' Avísale a un administrador.'}
            </p>
            {isManager && (
              <Button
                type="button"
                variant="outline"
                className="h-9 max-lg:h-11"
                onClick={() => onWriteOff(line.productId)}
              >
                Dar de baja
              </Button>
            )}
          </div>
        ) : (
          <p className="text-muted-foreground">
            No quedan lotes con existencias.
          </p>
        )
      ) : (
        <>
          {required === null && (
            <p className="text-muted-foreground">Escribe primero la cantidad.</p>
          )}
          <ul className="flex max-h-56 flex-col gap-1.5 overflow-y-auto">
            {lots.map((lot, i) => (
              <li
                key={lot.batch_id}
                className="flex items-center gap-2 rounded-lg border border-border p-1"
              >
                <button
                  type="button"
                  disabled={required === null}
                  onClick={() => choose(entries[i])}
                  className="min-h-11 min-w-0 flex-1 rounded-md px-1.5 text-left hover:bg-muted focus-visible:outline-2 focus-visible:outline-monte disabled:opacity-60"
                >
                  <span className="block truncate font-mono font-semibold">
                    {lot.lot_code}
                  </span>
                  <span className="block text-xs text-muted-foreground">
                    vence {formatShortDate(lot.expires_on)} ·{' '}
                    {expiryDayCopy(
                      batchDaysLeft(
                        { expires_on: lot.expires_on, is_expired: false },
                        today,
                      ),
                    )}{' '}
                    · {formatMilli(entries[i].availableMilli)} {unit}
                  </span>
                </button>
                {manual && (
                  <Input
                    inputMode="decimal"
                    autoComplete="off"
                    maxLength={15}
                    aria-label={`Cantidad del lote ${lot.lot_code} en ${unit}`}
                    placeholder="0"
                    value={entries[i].raw}
                    onChange={(e) =>
                      setTyped({ ...typed, [lot.batch_id]: e.target.value })
                    }
                    onKeyDown={(e) => {
                      if (e.key !== 'Enter') return
                      e.preventDefault()
                      if (!e.repeat) apply()
                    }}
                    className="h-9 w-20 shrink-0 bg-card text-center tabular-nums max-lg:h-11"
                  />
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      {manual && lots.length > 0 && required !== null && (
        <>
          <p aria-live="polite" className="font-semibold tabular-nums">
            Asignadas {formatMilli(split.assignedMilli)} de{' '}
            {formatMilli(required)} {unit}
          </p>
          {split.error && (
            <p role="alert" className="text-xs font-semibold text-destructive">
              {split.error}
            </p>
          )}
          <Button
            type="button"
            className="h-9 max-lg:h-11"
            disabled={!split.picks}
            onClick={apply}
          >
            Aplicar lotes
          </Button>
        </>
      )}
    </div>
  )
}

const pill =
  'inline-flex h-7 items-center gap-1 rounded-full border border-border px-2.5 text-xs text-muted-foreground hover:bg-muted focus-visible:outline-2 focus-visible:outline-monte disabled:opacity-50'

/** The lot under a product's name in the cart table. */
export function LotPopover({
  disabled,
  ...props
}: Omit<LotPickerProps, 'onDone'> & { disabled: boolean }) {
  const [open, setOpen] = useState(false)
  const summary = lotSummary(props.priced.line.picks)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        disabled={disabled}
        aria-label={`Lote de ${lineName(props.priced)}: ${summary}`}
        className={pill}
      >
        {summary}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-96 p-3">
        <p className="truncate font-bold">{lineName(props.priced)}</p>
        <p className="text-xs text-muted-foreground">
          Lote (existencias en unidades base)
        </p>
        <LotPickerFields {...props} onDone={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  )
}

/** The lot inside the line sheet on narrow screens; closed until asked. */
export function LotSection({
  disabled,
  ...props
}: Omit<LotPickerProps, 'onDone'> & { disabled: boolean }) {
  const [open, setOpen] = useState(false)
  const triggerRef = useRef<HTMLButtonElement>(null)
  return (
    <div className="flex w-full flex-col gap-2">
      <Button
        ref={triggerRef}
        type="button"
        variant="outline"
        className="h-11 w-full justify-between"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen(!open)}
      >
        Lote: {lotSummary(props.priced.line.picks)}
        <ChevronDownIcon className={cn(open && 'rotate-180')} />
      </Button>
      {open && !disabled && (
        <LotPickerFields
          {...props}
          onDone={() => {
            // The focused control is about to leave with the section.
            triggerRef.current?.focus()
            setOpen(false)
          }}
        />
      )}
    </div>
  )
}
