import { useEffect, useRef, useState } from 'react'
import { useElementWidth } from '@/hooks/use-element-width'
import {
  axisTicks,
  compactCop,
  labelIndexes,
  type SalesBucket,
  salesCount,
  wholeCop,
} from '@/lib/reports'

const HEIGHT = 200
const AXIS = 66
const TOP = 10
const LABELS = 24
const TOOLTIP = 190

/** A bar with its free end rounded, up or down from zero. */
function barPath(x: number, width: number, zero: number, end: number): string {
  const r = Math.min(4, width / 2, Math.abs(zero - end))
  const inner = end < zero ? end + r : end - r
  return `M${x} ${zero}V${inner}Q${x} ${end} ${x + r} ${end}H${x + width - r}Q${x + width} ${end} ${x + width} ${inner}V${zero}Z`
}

/**
 * Bars of what was sold. The table below it has the same figures, so a screen
 * reader skips the drawing.
 */
export function SalesChart({ buckets }: { buckets: SalesBucket[] }) {
  const [ref, width] = useElementWidth<HTMLDivElement>()
  const [active, setActive] = useState<number | null>(null)
  // A finger has no hover: its taps open and close the tooltip.
  const tapped = useRef(false)
  useEffect(() => {
    if (active === null) return
    const dismiss = (e: PointerEvent) => {
      if (!(e.target as Element).closest('[data-sales-chart]')) setActive(null)
    }
    document.addEventListener('pointerdown', dismiss)
    return () => document.removeEventListener('pointerdown', dismiss)
  }, [active])
  const ticks = axisTicks(buckets.map((b) => b.total_cents))
  const low = ticks[0]
  const high = ticks.at(-1)!
  const plot = Math.max(0, width - AXIS)
  const slot = plot / buckets.length
  const bar = Math.max(2, Math.min(24, slot * 0.66))
  const y = (cents: number) =>
    high === low
      ? HEIGHT
      : TOP + ((high - cents) / (high - low)) * (HEIGHT - TOP)
  const labels = new Set(labelIndexes(buckets.length, Math.floor(plot / 52)))
  const shown = active === null ? undefined : buckets[active]
  const center = active === null ? 0 : AXIS + slot * (active + 0.5)

  return (
    <div
      ref={ref}
      aria-hidden="true"
      data-sales-chart=""
      className="relative touch-pan-y"
      onPointerLeave={(e) => {
        // A lifted finger also leaves, and must not take the tooltip along.
        if (e.pointerType === 'mouse') setActive(null)
      }}
    >
      {width > 0 && (
        <svg
          width={width}
          height={HEIGHT + LABELS}
          className="block overflow-visible text-[11px] tabular-nums"
        >
          {ticks.map((tick) => (
            <g key={tick}>
              <line
                x1={AXIS}
                x2={width}
                y1={y(tick)}
                y2={y(tick)}
                stroke={tick === 0 ? 'var(--border-strong)' : 'var(--border)'}
              />
              <text
                x={0}
                y={y(tick)}
                dominantBaseline="middle"
                fill="var(--muted-foreground)"
              >
                {compactCop(tick)}
              </text>
            </g>
          ))}
          {buckets.map((bucket, i) => {
            const x = AXIS + slot * i
            return (
              <g key={bucket.key}>
                {bucket.total_cents !== 0 && (
                  <path
                    d={barPath(
                      x + (slot - bar) / 2,
                      bar,
                      y(0),
                      y(bucket.total_cents),
                    )}
                    fill={
                      bucket.total_cents < 0
                        ? 'var(--destructive)'
                        : 'var(--monte)'
                    }
                    opacity={active === null || active === i ? 1 : 0.45}
                  />
                )}
                {labels.has(i) && (
                  <text
                    x={x + slot / 2}
                    y={HEIGHT + 17}
                    textAnchor="middle"
                    fill="var(--muted-foreground)"
                  >
                    {bucket.shortLabel}
                  </text>
                )}
                {/* The whole column answers, not only its bar. */}
                <rect
                  x={x}
                  y={0}
                  width={slot}
                  height={HEIGHT}
                  fill="transparent"
                  onPointerEnter={(e) => {
                    if (e.pointerType === 'mouse') setActive(i)
                  }}
                  onPointerDown={(e) => {
                    tapped.current = e.pointerType !== 'mouse'
                  }}
                  // A click, unlike a press, does not come from scrolling.
                  onClick={() =>
                    setActive((current) =>
                      tapped.current && current === i ? null : i,
                    )
                  }
                />
              </g>
            )
          })}
        </svg>
      )}
      {shown && (
        <div
          className="pointer-events-none absolute top-0 z-10 rounded-lg bg-foreground px-2.5 py-2 text-background shadow-lg"
          style={{
            width: TOOLTIP,
            left:
              center + TOOLTIP + 14 > width
                ? Math.max(0, center - TOOLTIP - 14)
                : center + 14,
          }}
        >
          <p className="text-[11px] font-medium">{shown.label}</p>
          <p className="text-[13px] font-bold tabular-nums">
            {wholeCop(shown.total_cents)}
          </p>
          <p className="text-[11px] tabular-nums">
            {salesCount(shown.sale_count)}
          </p>
        </div>
      )}
    </div>
  )
}
