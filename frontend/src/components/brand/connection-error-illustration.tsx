import { type CSSProperties, useLayoutEffect, useRef } from 'react'
import {
  between,
  clamp,
  createAir,
  easeOut,
  fixed,
  getPart,
  playWhileVisible,
  type Point,
  type Scene,
  smoothPath,
} from '@/components/brand/illustration-motion'

const order = (i: number) => ({ '--i': i }) as CSSProperties

/* ---------- Load error: a tin-can telephone whose pita snapped ---------- */

const ROPE_POINTS = 10
const CAN_LEFT = { x: 72, y: 66 }
const CAN_RIGHT = { x: 164, y: 66 }
const ROPE_LEFT = 48.5 // the pita does not break exactly in the middle
const ROPE_RIGHT = CAN_RIGHT.x - CAN_LEFT.x - ROPE_LEFT
const MEET_AT = 0.7
const SNAP_AT = 1.35

// Still pose, taken from where the simulation settles.
const ROPE_REST = {
  left: {
    d: 'M72 66 Q77.1 67.9 78.6 70.1 Q80.2 72.3 80.5 75 Q80.9 77.6 81.1 80.3 Q81.3 83 80.9 85.7 Q80.5 88.3 81 91 Q81.6 93.6 81.2 96.3 Q80.8 98.9 81.3 101.6 Q81.9 104.2 81.1 109.5',
    end: 'translate(81.1 109.5) rotate(88.1)',
  },
  right: {
    d: 'M164 66 Q159.4 67.7 158.1 69.7 Q156.7 71.7 156.5 74.1 Q156.2 76.5 156.1 78.9 Q156 81.3 156.4 83.7 Q156.8 86.1 156.4 88.5 Q156 90.8 156.4 93.2 Q156.9 95.6 156.4 98 Q155.9 100.4 156.8 105.1',
    end: 'translate(156.8 105.1) rotate(90.4)',
  },
}

/** Half of the pita, fixed to its can: Verlet points with a little stiffness, like real twine. */
function createRope(anchor: Point, dir: 1 | -1, length: number) {
  const segment = length / (ROPE_POINTS - 1)
  let now: Point[] = []
  let before: Point[] = []

  /** Straight towards the other can. `reach` goes from 0 (at the can) to 1 (they touch). */
  const stretch = (reach: number, shake: number) => {
    now = Array.from({ length: ROPE_POINTS }, (_, i) => {
      const s = (i / (ROPE_POINTS - 1)) * reach
      return {
        x: anchor.x + dir * s * length,
        y: anchor.y + Math.sin((s * Math.PI) / 2) * shake,
      }
    })
  }

  return {
    stretch,
    snap(dt: number) {
      const kick = between(50, 110)
      before = now.map((p, i) => {
        const s = i / (ROPE_POINTS - 1)
        return {
          x: p.x + dir * 150 * s * s * dt,
          y: p.y + kick * s * s * dt,
        }
      })
    },
    push(speed: number) {
      before = before.map((p, i) => ({
        x: p.x - (speed * i) / (ROPE_POINTS - 1),
        y: p.y,
      }))
    },
    step(dt: number, wind: number) {
      const keep = 1 - 1.9 * dt
      for (let i = 1; i < ROPE_POINTS; i++) {
        const p = now[i]
        const old = before[i]
        before[i] = p
        now[i] = {
          x: p.x + (p.x - old.x) * keep + wind * 75 * dt * dt,
          y: p.y + (p.y - old.y) * keep + 620 * dt * dt,
        }
      }
      for (let pass = 0; pass < 14; pass++) {
        // The knot inside the can points the twine outwards before it falls.
        const first = now[1]
        first.x += (anchor.x + dir * segment * 0.94 - first.x) * 0.3
        first.y += (anchor.y + segment * 0.34 - first.y) * 0.3
        for (let i = 1; i < ROPE_POINTS; i++) {
          hold(now[i - 1], now[i], i > 1, segment, 1)
        }
        for (let i = 2; i < ROPE_POINTS; i++) {
          hold(now[i - 2], now[i], i > 2, segment * 1.96, 0.05)
        }
        now[0] = { ...anchor }
      }
    },
    points: () => now,
    /** Places the frayed tip at the loose end, following its last segment. */
    end() {
      const tip = now[ROPE_POINTS - 1]
      const prev = now[ROPE_POINTS - 3]
      const angle =
        (Math.atan2(tip.y - prev.y, tip.x - prev.x) * 180) / Math.PI
      return `translate(${fixed(tip.x)} ${fixed(tip.y)}) rotate(${angle.toFixed(1)})`
    },
  }
}

/** Moves two points towards their resting distance; `free` tells whether the first may move. */
function hold(
  p: Point,
  q: Point,
  free: boolean,
  length: number,
  firmness: number,
) {
  const dx = q.x - p.x
  const dy = q.y - p.y
  const distance = Math.hypot(dx, dy) || 0.001
  const fix = ((distance - length) / distance) * firmness
  const share = free ? 0.5 : 1
  q.x -= dx * fix * share
  q.y -= dy * fix * share
  if (free) {
    p.x += dx * fix * share
    p.y += dy * fix * share
  }
}

function createPhoneScene(svg: SVGSVGElement) {
  const ropes = [
    createRope(CAN_LEFT, 1, ROPE_LEFT),
    createRope(CAN_RIGHT, -1, ROPE_RIGHT),
  ] as const
  const sides = ['left', 'right'] as const
  const lines = sides.map((side) => getPart<SVGPathElement>(svg, side))
  const ends = sides.map((side) => getPart<SVGGElement>(svg, `${side}-end`))
  let air = createAir()
  let time = 0
  let snapped = false

  const scene: Scene = {
    begin() {
      air = createAir()
      time = 0
      snapped = false
      svg.dataset.state = 'calling'
      for (const rope of ropes) rope.stretch(0.02, 0)
    },
    step(dt) {
      time += dt
      const wind = air(dt)
      if (snapped) {
        for (const rope of ropes) rope.step(dt, wind)
        return
      }
      // Both halves reach for each other, pull tight, tremble and give up.
      const reach = easeOut(clamp((time - 0.2) / (MEET_AT - 0.2), 0.02, 1))
      const strain = clamp((time - MEET_AT) / (SNAP_AT - MEET_AT), 0, 1)
      const shake =
        Math.sin(time * 95) * (0.3 + 1.5 * strain) * Math.sign(strain)
      for (const rope of ropes) rope.stretch(reach, shake)
      if (time >= SNAP_AT) {
        for (const rope of ropes) rope.snap(dt)
        snapped = true
        svg.dataset.state = 'snapped'
      }
    },
    draw() {
      ropes.forEach((rope, i) => {
        lines[i].setAttribute('d', smoothPath(rope.points()))
        ends[i].setAttribute('transform', rope.end())
      })
    },
    rest() {
      delete svg.dataset.state
      sides.forEach((side, i) => {
        lines[i].setAttribute('d', ROPE_REST[side].d)
        ends[i].setAttribute('transform', ROPE_REST[side].end)
      })
    },
  }
  const push = (speed: number) => {
    if (snapped) for (const rope of ropes) rope.push(speed)
  }
  return { scene, push }
}

/**
 * Something could not load: the call does not go through because the pita broke. `compact` keeps
 * the same scale and only drops the counter around the cans, for sheets and small panels.
 */
export function ConnectionErrorIllustration({
  compact = false,
}: {
  compact?: boolean
}) {
  const svgRef = useRef<SVGSVGElement>(null)

  useLayoutEffect(() => {
    const svg = svgRef.current
    if (!svg) return
    const { scene, push } = createPhoneScene(svg)
    const target = getPart<SVGPathElement>(svg, 'rope-hit')
    const brush = (e: PointerEvent) =>
      push(clamp(e.movementX * 0.02, -0.16, 0.16))
    target.addEventListener('pointermove', brush)
    const stop = playWhileVisible(svg, scene)
    return () => {
      stop()
      target.removeEventListener('pointermove', brush)
    }
  }, [])

  return (
    <svg
      ref={svgRef}
      xmlns="http://www.w3.org/2000/svg"
      width={compact ? 204 : 268}
      height={compact ? 84 : 139}
      viewBox={compact ? '18 36 204 84' : '0 0 236 122'}
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="kx-ill kx-ill-phone"
    >
      <path
        d="M8 115.4 C80 114.4 160 116.4 228 115.2"
        stroke="#1C1B18"
        strokeWidth="1.75"
      />

      {/* This side: a carton and the can someone is talking into */}
      <g
        className="kx-ill-put"
        style={order(0)}
        stroke="#1C1B18"
        strokeWidth="1.75"
      >
        <path
          d="M24 82.6 C36.6 81.9 49 83.2 61.8 82.5 C62.2 93.4 61.6 104.2 61.9 115 C49.2 115.6 36.6 114.6 23.9 115.1 C23.5 104.2 24.3 93.4 24 82.6 Z"
          fill="#E6EFE9"
        />
        <path
          d="M38 82.4 C38.2 86.4 37.8 90.2 38 94 L47.8 93.9 C47.6 90.2 47.9 86.4 47.7 82.6"
          fill="#F8F5EF"
          strokeWidth="1.5"
        />
        <path d="M30 107.4 L37 107.3" stroke="#8A8377" strokeWidth="1.5" />
        <path
          d="M33 50.2 C44.4 49.6 56.4 50.9 67.6 50.3 C73.6 51.4 73.6 80.8 67.6 82 C56.4 82.5 44.4 81.4 33 82 Z"
          fill="#F8F5EF"
        />
        <path
          d="M44.4 50.2 C48.6 58.6 48.6 73.6 44.4 81.9 L60.4 82 C64.8 73.6 64.8 58.6 60.4 50.5 Z"
          fill="#1F5C43"
        />
        <path
          d="M33 50.2 C26.4 51.4 26.4 80.8 33 82 C39.6 80.8 39.6 51.4 33 50.2 Z"
          fill="#E6EFE9"
        />
        <path
          d="M54.4 62.6 C55.6 65 55.6 67.6 54.4 70"
          stroke="#F2B632"
          strokeWidth="2"
        />
      </g>
      {!compact && (
      <g stroke="#2F4A7A" strokeWidth="2">
        <path
          className="kx-ill-voice"
          style={order(0)}
          d="M20.4 58.6 C17 63.4 17 69 20.4 73.8"
        />
        <path
          className="kx-ill-voice"
          style={order(1)}
          d="M13.2 53.6 C7.4 61.4 7.4 71 13.2 78.8"
        />
      </g>
      )}

      {/* The other side: the libretas, and a can that hears nothing */}
      <g
        className="kx-ill-put"
        style={order(1)}
        stroke="#1C1B18"
        strokeWidth="1.75"
      >
        <path
          d="M170 104.4 C185 103.7 200 105 215.4 104.3 C215.8 108 215.3 111.6 215.6 115.1 C200 115.7 185 114.6 170.2 115.2 C169.8 111.6 170.2 108 170 104.4 Z"
          fill="#F2B632"
        />
        <path
          d="M174.4 93.4 C188 92.8 204 94 218.8 93.3 C219.2 97 218.7 100.6 219 104.2 C204 104.8 188.6 103.8 174.2 104.4 C174 100.6 174.6 97 174.4 93.4 Z"
          fill="#FFFFFF"
        />
        <path
          d="M171.6 82.5 C186 81.8 201 83.2 216.2 82.5 C216.5 86.2 216 89.8 216.3 93.3 C201 93.9 186 92.8 171.7 93.4 C171.4 89.8 171.9 86.2 171.6 82.5 Z"
          fill="#E6EFE9"
        />
        <path
          d="M180 104.6 L180.2 115 M184.2 93.4 L184.4 104.2 M181.6 82.6 L181.8 93.2"
          strokeWidth="1.5"
        />
        <path
          d="M190.6 98.9 C198 98.4 205.4 99.3 212.6 98.8 M188.2 87.9 C192.6 87.6 197 88.2 201.4 87.8"
          stroke="#8A8377"
          strokeWidth="1.5"
        />
        <path
          d="M203 50.2 C191.6 49.6 179.6 50.9 168.4 50.3 C162.4 51.4 162.4 80.8 168.4 82 C179.6 82.5 191.6 81.4 203 82 Z"
          fill="#F8F5EF"
        />
        <path
          d="M191.6 50.2 C187.4 58.6 187.4 73.6 191.6 81.9 L175.6 82 C171.2 73.6 171.2 58.6 175.6 50.5 Z"
          fill="#F2B632"
        />
        <path
          d="M203 50.2 C196.4 51.4 196.4 80.8 203 82 C209.6 80.8 209.6 51.4 203 50.2 Z"
          fill="#E6EFE9"
        />
        <path
          d="M181.6 62.6 C180.4 65 180.4 67.6 181.6 70"
          stroke="#1F5C43"
          strokeWidth="2"
        />
      </g>

      {/* Both halves of the pita */}
      <g className="kx-ill-fade" stroke="#1F5C43" strokeWidth="2">
        {(['left', 'right'] as const).map((side) => (
          <g key={side}>
            <path data-part={side} d={ROPE_REST[side].d} />
            <g data-part={`${side}-end`} transform={ROPE_REST[side].end}>
              <path
                className="kx-ill-fray"
                d="M0 0 C1.6 .2 3 1 4 2.7 M0 0 C1.8 0 3.4 .3 5.2 -.3 M0 0 C1.2 -.2 2.2 -.8 2.9 -2.1"
                strokeWidth="1.5"
              />
            </g>
          </g>
        ))}
      </g>
      <path
        data-part="rope-hit"
        d="M74 88 L162 88"
        stroke="transparent"
        strokeWidth="52"
        strokeLinecap="butt"
        pointerEvents="stroke"
      />

      {/* Where it broke */}
      <g stroke="#B42318" strokeWidth="2.25">
        <path
          className="kx-ill-burst"
          pathLength={1}
          d="M120.5 54 C120.8 50.6 120.2 47.4 120.5 44"
        />
        <path
          className="kx-ill-burst"
          pathLength={1}
          d="M110.1 57.4 C108.1 55 105.9 52.8 103.5 50.8"
        />
        <path
          className="kx-ill-burst"
          pathLength={1}
          d="M130.9 57.4 C132.9 55 135.1 52.8 137.5 50.8"
        />
      </g>
    </svg>
  )
}
