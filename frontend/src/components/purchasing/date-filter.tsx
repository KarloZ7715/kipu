import { CheckIcon, ChevronDownIcon } from 'lucide-react'
import { useState } from 'react'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { todayInColombia } from '@/lib/dates'
import {
  getDateFilterLabel,
  getDatePresets,
  parseValidCalendarDate,
} from '@/lib/kardex'
import { cn } from '@/lib/utils'

/** The same date presets and range as the kárdex filter. */
export function DateFilter({
  from,
  to,
  allDates = true,
  onChange,
}: {
  from: string
  to: string
  /** Offers no limit at all. */
  allDates?: boolean
  onChange: (from: string, to: string) => void
}) {
  const [open, setOpen] = useState(false)
  const today = todayInColombia()
  const presets = getDatePresets(today).filter((p) => allDates || p.from)
  // Some days two presets are the same dates. Without "all dates" the default
  // is this month, so it wins.
  const matching = presets.filter((p) => p.from === from && p.to === to)
  const current =
    (!allDates && matching.find((p) => p.label === 'Este mes')) || matching[0]

  const pickDay = (field: 'from' | 'to', raw: string) => {
    const day = raw ? parseValidCalendarDate(raw) : ''
    if (raw && !day) return
    if (field === 'from') onChange(day, day && to && day > to ? day : to)
    else onChange(day && from && day < from ? day : from, day)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className="kx-pick-btn"
        data-on={from || to ? '' : undefined}
      >
        <span>
          {current?.label ?? getDateFilterLabel(from, to, today, allDates)}
        </span>
        <ChevronDownIcon
          className="size-3.5 text-muted-foreground"
          aria-hidden="true"
        />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[316px] rounded-xl p-1.5">
        <div className="grid grid-cols-2 gap-0.5">
          {presets.map((preset) => {
            const active = preset === current
            return (
              <button
                key={preset.label}
                type="button"
                aria-pressed={active}
                onClick={() => {
                  setOpen(false)
                  onChange(preset.from, preset.to)
                }}
                className={cn(
                  'flex min-h-10 items-center justify-between gap-1 rounded-md px-2.5 text-left text-sm font-medium whitespace-nowrap hover:bg-background',
                  active && 'font-bold text-monte',
                )}
              >
                <span>{preset.label}</span>
                {active && (
                  <CheckIcon className="size-4" aria-hidden="true" />
                )}
              </button>
            )
          })}
        </div>
        <div className="mt-1.5 grid grid-cols-2 gap-2 border-t border-border/60 p-2.5">
          {(['from', 'to'] as const).map((field) => (
            <label key={field} className="text-xs font-semibold">
              {field === 'from' ? 'Desde' : 'Hasta'}
              <input
                type="date"
                value={field === 'from' ? from : to}
                max={today}
                onChange={(e) => pickDay(field, e.target.value)}
                className="mt-1 block h-10 w-full rounded-md border border-border bg-card px-2 text-[13px] font-normal"
              />
            </label>
          ))}
        </div>
      </PopoverContent>
    </Popover>
  )
}
