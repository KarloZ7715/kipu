import { Popover } from '@base-ui/react/popover'
import {
  type CSSProperties,
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react'

type NoteSize = 'default' | 'medium' | 'tall'

const NOTE_DIMENSIONS: Record<
  NoteSize,
  { width: number; height: number; paperBottom: number }
> = {
  default: { width: 290, height: 92, paperBottom: 72 },
  medium: { width: 320, height: 112, paperBottom: 92 },
  tall: { width: 320, height: 144, paperBottom: 124 },
}

const strokeVars = (dur: number, delay: number) =>
  ({ '--dur': `${dur}ms`, '--delay': `${delay}ms` }) as CSSProperties

/**
 * Generates an organic hand-drawn curve from the paper note edge
 * directly to the exact horizontal center (tipX) of the '?' trigger.
 */
function buildArrowPaths(tipX: number, width: number, paperBottom: number) {
  const clamped = Math.max(22, Math.min(width - 22, tipX))
  const dir = clamped >= width / 2 ? -1 : 1
  const startX = Math.max(26, Math.min(width - 26, clamped + dir * 26))
  const c1x = startX + dir * -2
  const c2x = clamped + dir * 10
  const tipY = paperBottom + 16.6

  const shaft = `M${startX.toFixed(1)} ${paperBottom} C${c1x.toFixed(1)} ${(paperBottom + 10.5).toFixed(1)} ${c2x.toFixed(1)} ${(paperBottom + 3.5).toFixed(1)} ${(clamped + dir * 3).toFixed(1)} ${(paperBottom + 7).toFixed(1)} C${clamped.toFixed(1)} ${(paperBottom + 8.6).toFixed(1)} ${clamped.toFixed(1)} ${(paperBottom + 12.5).toFixed(1)} ${clamped.toFixed(1)} ${tipY.toFixed(1)}`
  const head = `M${(clamped - 4).toFixed(1)} ${(paperBottom + 13).toFixed(1)} C${(clamped - 2.4).toFixed(1)} ${(paperBottom + 14).toFixed(1)} ${(clamped - 1).toFixed(1)} ${(paperBottom + 15.4).toFixed(1)} ${clamped.toFixed(1)} ${(paperBottom + 17.2).toFixed(1)} C${(clamped + 1).toFixed(1)} ${(paperBottom + 15.2).toFixed(1)} ${(clamped + 2.4).toFixed(1)} ${(paperBottom + 13.8).toFixed(1)} ${(clamped + 4.2).toFixed(1)} ${(paperBottom + 12.8).toFixed(1)}`
  return { shaft, head, clamped }
}

export function HelpNotePopover({
  title,
  size = 'default',
  children,
}: {
  title: string
  size?: NoteSize
  children: ReactNode
}) {
  const { width, height, paperBottom } = NOTE_DIMENSIONS[size]
  const [open, setOpen] = useState(false)
  const [tipX, setTipX] = useState(Math.round(width * 0.67))
  const triggerRef = useRef<HTMLButtonElement>(null)
  const popupRef = useRef<HTMLDivElement>(null)

  const syncArrowTarget = useCallback(() => {
    const triggerEl = triggerRef.current
    const popupEl = popupRef.current
    if (!triggerEl || !popupEl) return
    const triggerRect = triggerEl.getBoundingClientRect()
    const popupRect = popupEl.getBoundingClientRect()
    if (popupRect.width === 0) return
    const triggerCenter = triggerRect.left + triggerRect.width / 2
    setTipX(triggerCenter - popupRect.left)
  }, [])

  useEffect(() => {
    if (!open) return
    const rafId = requestAnimationFrame(syncArrowTarget)
    window.addEventListener('resize', syncArrowTarget)
    window.addEventListener('scroll', syncArrowTarget, true)
    return () => {
      cancelAnimationFrame(rafId)
      window.removeEventListener('resize', syncArrowTarget)
      window.removeEventListener('scroll', syncArrowTarget, true)
    }
  }, [open, syncArrowTarget])

  const { shaft, head, clamped } = buildArrowPaths(tipX, width, paperBottom)
  const rightEdge = width - 4
  const foldX = width - 22
  const bottomEdge = paperBottom - 1.4
  const paperPath = `M10 3.4 C${Math.round(width * 0.31)} 2.2 ${Math.round(width * 0.62)} 4.2 ${foldX} 3 L${rightEdge} 19 C${rightEdge + 0.8} ${Math.round(bottomEdge * 0.48)} ${rightEdge - 0.6} ${Math.round(bottomEdge * 0.72)} ${rightEdge + 0.2} ${(bottomEdge - 8.6).toFixed(1)} C${rightEdge + 0.2} ${(bottomEdge - 3).toFixed(1)} ${(rightEdge - 3).toFixed(1)} ${bottomEdge.toFixed(1)} ${(rightEdge - 8.4).toFixed(1)} ${bottomEdge.toFixed(1)} C${Math.round(width * 0.65)} ${(bottomEdge + 1.2).toFixed(1)} ${Math.round(width * 0.34)} ${(bottomEdge - 1.2).toFixed(1)} 11 ${(bottomEdge + 0.2).toFixed(1)} C5.8 ${(bottomEdge + 0.2).toFixed(1)} 3.2 ${(bottomEdge - 2.8).toFixed(1)} 3.4 ${(bottomEdge - 8.2).toFixed(1)} C4.2 ${Math.round(bottomEdge * 0.64)} 2.6 ${Math.round(bottomEdge * 0.38)} 3.4 10.6 C3.5 6 5.8 3.6 10 3.4 Z`
  const foldPath = `M${foldX} 3 C${foldX + 0.6} 8.4 ${foldX} 13.4 ${foldX + 0.8} 17.6 C${foldX + 6.4} 18.4 ${foldX + 12.4} 18.2 ${rightEdge} 19 Z`

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        ref={triggerRef}
        openOnHover
        delay={250}
        closeDelay={100}
        aria-label={`Ayuda: ${title}`}
        className="relative inline-flex size-4.5 shrink-0 cursor-pointer before:absolute before:-inset-[14px] before:content-[''] items-center justify-center rounded-full border border-border-strong/70 bg-paper-note text-[11px] font-bold text-maiz-ink transition-colors hover:border-monte hover:text-monte focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
      >
        ?
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner
          side="top"
          align="center"
          sideOffset={6}
          collisionPadding={12}
          collisionAvoidance={{
            side: 'flip',
            align: 'shift',
            fallbackAxisSide: 'none',
          }}
          className="isolate z-50"
        >
          <Popover.Popup
            ref={popupRef}
            className="note"
            data-size={size}
            initialFocus={false}
            style={{
              width: `${width}px`,
              height: `${height}px`,
              transformOrigin: `${clamped}px 100%`,
            }}
          >
            <svg
              xmlns="http://www.w3.org/2000/svg"
              width={width}
              height={height}
              viewBox={`0 0 ${width} ${height}`}
              fill="none"
              aria-hidden="true"
            >
              <g className="note-paper">
                <path
                  transform="translate(2 2)"
                  d={paperPath}
                  fill="#1C1B18"
                  fillOpacity="0.12"
                />
                <path
                  d={paperPath}
                  fill="#FFF8E1"
                  stroke="#1C1B18"
                  strokeWidth="1.5"
                  strokeLinejoin="round"
                />
                <path
                  d={foldPath}
                  fill="#F2B632"
                  stroke="#1C1B18"
                  strokeWidth="1.5"
                  strokeLinejoin="round"
                />
                <path
                  className="stroke"
                  pathLength={1}
                  style={strokeVars(200, 140)}
                  d="M14.5 29.6 C50 28 90 30.6 128 28.4"
                  stroke="#F2B632"
                  strokeWidth="2.5"
                />
              </g>
              <g
                className="note-arrow"
                stroke="#1F5C43"
                strokeWidth="2"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <path
                  className="stroke"
                  pathLength={1}
                  style={strokeVars(200, 160)}
                  d={shaft}
                />
                <path
                  className="stroke"
                  pathLength={1}
                  style={strokeVars(90, 340)}
                  d={head}
                />
              </g>
            </svg>
            <Popover.Title className="note-title">{title}</Popover.Title>
            <Popover.Description
              className="note-text"
              style={{ width: `${width - 28}px` }}
            >
              {children}
            </Popover.Description>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}
