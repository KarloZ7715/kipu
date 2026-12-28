import { type CSSProperties, useLayoutEffect, useRef } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

/* ---------- Motion runtime: refs and SVG attributes only, no React renders ---------- */

type Scene = {
  /** Resets the scene to its first frame. */
  begin: () => void
  /** Advances the simulation by a fixed step, in seconds. */
  step: (dt: number) => void
  draw: () => void
  /** Puts the drawing in its still pose (reduced motion). */
  rest: () => void
}

const STEP = 1 / 240

/** Runs a scene only while it is on screen and the user has not asked for reduced motion. */
function playWhileVisible(svg: SVGSVGElement, scene: Scene): () => void {
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
  let frame = 0
  let last = 0
  let pending = 0
  let visible = false

  const tick = (now: number) => {
    // Coming back from a hidden tab must not fast-forward the simulation.
    pending += Math.min((now - last) / 1000, 0.05)
    last = now
    while (pending >= STEP) {
      scene.step(STEP)
      pending -= STEP
    }
    scene.draw()
    frame = requestAnimationFrame(tick)
  }
  const stop = () => {
    cancelAnimationFrame(frame)
    frame = 0
  }
  const sync = () => {
    if (!visible || reduced.matches) return stop()
    if (frame) return
    last = performance.now()
    frame = requestAnimationFrame(tick)
  }
  const reset = () => {
    if (reduced.matches) {
      stop()
      scene.rest()
      return
    }
    scene.begin()
    scene.draw()
    sync()
  }

  const observer = new IntersectionObserver((entries) => {
    visible = entries[entries.length - 1].isIntersecting
    sync()
  })
  reset()
  observer.observe(svg)
  reduced.addEventListener('change', reset)
  return () => {
    stop()
    observer.disconnect()
    reduced.removeEventListener('change', reset)
  }
}

const between = (min: number, max: number) => min + Math.random() * (max - min)
const clamp = (v: number, min: number, max: number) =>
  Math.min(max, Math.max(min, v))
const easeOut = (t: number) => 1 - (1 - t) ** 3

/**
 * The draft in the shop: a slow random drift plus a stray gust every few seconds.
 * Nothing in it is periodic, so whatever hangs in it never repeats a cycle.
 */
function createAir() {
  let drift = 0
  let smooth = 0
  let wait = between(3, 5)
  let gust = { age: 0, span: 0, force: 0 }

  return (dt: number): number => {
    // Uniform noise is enough here: the low-pass below hides its shape.
    drift += (-drift / 1.4) * dt + between(-1, 1) * Math.sqrt(dt)
    smooth += (drift - smooth) * dt * 2.5

    if (gust.span === 0) {
      wait -= dt
      if (wait <= 0) {
        gust = {
          age: 0,
          span: between(0.5, 1.2),
          force: between(0.8, 1.7) * (Math.random() < 0.6 ? -1 : 1),
        }
      }
      return smooth
    }
    gust.age += dt
    const p = gust.age / gust.span
    if (p >= 1) {
      gust = { age: 0, span: 0, force: 0 }
      wait = between(2.5, 7)
      return smooth
    }
    // Arrives faster than it leaves.
    return smooth + gust.force * Math.sin(Math.PI * p ** 0.6) ** 2
  }
}

type Point = { x: number; y: number }

const fixed = (n: number) => n.toFixed(2)

/** Smooth path through points, with the same soft joints as the hand-drawn strokes. */
function smoothPath(points: ReadonlyArray<Point>): string {
  let d = `M${fixed(points[0].x)} ${fixed(points[0].y)}`
  for (let i = 1; i < points.length - 1; i++) {
    const p = points[i]
    const next = points[i + 1]
    const end =
      i === points.length - 2
        ? next
        : { x: (p.x + next.x) / 2, y: (p.y + next.y) / 2 }
    d += ` Q${fixed(p.x)} ${fixed(p.y)} ${fixed(end.x)} ${fixed(end.y)}`
  }
  return d
}

function getPart<T extends SVGElement>(svg: SVGSVGElement, name: string): T {
  return svg.querySelector<T>(`[data-part="${name}"]`)!
}

const order = (i: number) => ({ '--i': i }) as CSSProperties

/* ---------- Empty kárdex: the shop's corner ---------- */

const NAIL = { x: 281, y: 74 }
const KNOT = { x: 281, y: 115 }

// Pencil hanging from a pita: a light string and a rigid rod joined at the knot.
const STRING = KNOT.y - NAIL.y
const ROD_CENTER = 30
const ROD_INERTIA = 300 + ROD_CENTER ** 2 // per unit of mass, around the knot
const TOTAL_MASS = 1.12 // pencil 1, knot .12
const GRAVITY = 1250

/** Solves both joints together, so the pencil lags and whips behind its string. */
function createPencil() {
  let a = 0 // string angle from vertical, radians
  let b = 0 // pencil angle from vertical
  let va = 0
  let vb = 0

  return {
    release() {
      a = 0.2
      b = 0.27
      va = 0
      vb = 0
    },
    push(speed: number) {
      vb = clamp(vb + speed, -1.5, 1.5)
      va = clamp(va + speed * 0.45, -1, 1)
    },
    step(dt: number, wind: number) {
      const sin = Math.sin(a - b)
      const coupling = STRING * ROD_CENTER * Math.cos(a - b)
      const m11 = TOTAL_MASS * STRING ** 2
      const spin = STRING * ROD_CENTER * sin
      // Air drag, friction at the knot and the draft on the pencil's side.
      const joint = 420 * (vb - va)
      const f1 =
        -spin * vb * vb -
        TOTAL_MASS * GRAVITY * STRING * Math.sin(a) -
        900 * va +
        joint +
        wind * STRING * 42
      const f2 =
        spin * va * va -
        GRAVITY * ROD_CENTER * Math.sin(b) -
        500 * vb -
        joint +
        wind * ROD_CENTER * 42
      const det = m11 * ROD_INERTIA - coupling * coupling
      va += ((f1 * ROD_INERTIA - f2 * coupling) / det) * dt
      vb += ((f2 * m11 - f1 * coupling) / det) * dt
      a += va * dt
      b += vb * dt
    },
    // SVG rotates clockwise; a positive angle here swings to the right.
    angles: () => ({
      string: (-a * 180) / Math.PI,
      pencil: ((a - b) * 180) / Math.PI,
    }),
  }
}

const STEAM_SURFACE = 163
const STEAM_REACH = 42
const STEAM_REST = [
  'M44 160.5 C40.6 156 47.4 152.4 44.2 146.6',
  'M50.6 158 C47 152.6 54.4 148 50.6 140.6',
  'M57.2 160.5 C53.8 156 60.4 152.6 57.4 147.4',
]

/** One wisp: leaves the cup, stretches, curls more the higher it gets and thins out. */
function createWisp(x: number, firstDelay: number) {
  let age = 0
  let life = 1
  let reach = STEAM_REACH
  let phase = 0
  let speed = 1
  const renew = (delay: number) => {
    age = -delay
    life = between(3.2, 4.8)
    reach = STEAM_REACH * between(0.75, 1.1)
    phase = between(0, Math.PI * 2)
    speed = between(1.5, 2.3)
  }
  return {
    begin: () => renew(firstDelay),
    step(dt: number) {
      age += dt
      if (age >= life) renew(between(0.05, 0.6))
    },
    shape(lean: number) {
      const p = clamp(age / life, 0, 1)
      const top = reach * (0.12 + 0.88 * easeOut(p))
      const bottom = reach * 0.62 * p ** 1.5
      const points: Point[] = []
      for (let i = 0; i <= 7; i++) {
        const h = bottom + ((top - bottom) * i) / 7
        const up = h / STEAM_REACH
        points.push({
          x:
            x +
            (0.8 + 3.4 * up) * Math.sin(h * 0.26 - age * speed + phase) +
            lean * 5 * up * up,
          y: STEAM_SURFACE - h,
        })
      }
      const opacity = Math.min(1, p / 0.18) * Math.min(1, (1 - p) / 0.5)
      return { d: smoothPath(points), opacity }
    },
  }
}

function createShopScene(svg: SVGSVGElement) {
  const string = getPart<SVGGElement>(svg, 'string')
  const pencilGroup = getPart<SVGGElement>(svg, 'pencil')
  const steam = STEAM_REST.map((_, i) =>
    getPart<SVGPathElement>(svg, `steam-${i}`),
  )
  const pencil = createPencil()
  const wisps = [
    createWisp(44, 0.7),
    createWisp(50.6, 1.9),
    createWisp(57.2, 3),
  ]
  let air = createAir()
  let lean = 0

  const scene: Scene = {
    begin() {
      air = createAir()
      lean = 0
      pencil.release()
      for (const wisp of wisps) wisp.begin()
    },
    step(dt) {
      const wind = air(dt)
      lean += (wind - lean) * dt * 1.8 // steam answers later than the pencil
      pencil.step(dt, wind)
      for (const wisp of wisps) wisp.step(dt)
    },
    draw() {
      const angle = pencil.angles()
      string.setAttribute(
        'transform',
        `rotate(${angle.string.toFixed(3)} ${NAIL.x} ${NAIL.y})`,
      )
      pencilGroup.setAttribute(
        'transform',
        `rotate(${angle.pencil.toFixed(3)} ${KNOT.x} ${KNOT.y})`,
      )
      wisps.forEach((wisp, i) => {
        const { d, opacity } = wisp.shape(lean)
        steam[i].setAttribute('d', d)
        steam[i].setAttribute('opacity', opacity.toFixed(3))
      })
    },
    rest() {
      string.removeAttribute('transform')
      pencilGroup.removeAttribute('transform')
      steam.forEach((path, i) => {
        path.setAttribute('d', STEAM_REST[i])
        path.setAttribute('opacity', '1')
      })
    },
  }
  return { scene, push: pencil.push }
}

const LIBRETA_RINGS = [104, 121, 138, 155, 172, 189, 206, 223, 240]
  .map(
    (x) =>
      `M${x} 104 C${x - 2.6} 103.6 ${x - 2.8} 94.4 ${x + 0.4} 94.2 C${x + 3.4} 94.2 ${x + 3} 99.4 ${x + 2.2} 101.4`,
  )
  .join(' ')

/**
 * Product without movements: a stocked shelf with one place still empty, the libreta with the
 * same three columns as the table, a tinto and the pencil hanging from its pita.
 */
export function EmptyKardexIllustration() {
  const svgRef = useRef<SVGSVGElement>(null)

  useLayoutEffect(() => {
    const svg = svgRef.current
    if (!svg) return
    const { scene, push } = createShopScene(svg)
    const target = getPart<SVGPathElement>(svg, 'pencil-hit')
    // The pointer drags the pencil along as it brushes past; a tap flicks it.
    const brush = (e: PointerEvent) =>
      push(clamp(e.movementX * 0.045, -0.5, 0.5))
    const flick = () => push(Math.random() < 0.5 ? -1.1 : 1.1)
    target.addEventListener('pointermove', brush)
    target.addEventListener('pointerdown', flick)
    const stop = playWhileVisible(svg, scene)
    return () => {
      stop()
      target.removeEventListener('pointermove', brush)
      target.removeEventListener('pointerdown', flick)
    }
  }, [])

  return (
    <svg
      ref={svgRef}
      xmlns="http://www.w3.org/2000/svg"
      width="352"
      height="214"
      viewBox="0 0 352 214"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="kx-ill"
    >
      <g stroke="#1C1B18" strokeWidth="1.75">
        {/* Shelf */}
        <path
          d="M66 74 L66.4 91 M66.3 88.6 C71.6 85.4 75.4 80.4 76.4 74.4 M300 74 L299.7 91 M299.8 88.6 C294.6 85.4 290.8 80.4 289.8 74.4"
          strokeWidth="1.5"
        />
        <path
          d="M34 66.4 C124 65.5 230 67.2 330 66.3 L330 73.6 C230 74.4 124 72.8 34 73.7 Z"
          fill="#F8F5EF"
        />
        {/* Bag of rice */}
        <g className="kx-ill-put" style={order(0)}>
          <path
            d="M48 65.6 C45.6 54 46 42.6 49 33.4 C47.2 30.4 46.8 27.4 47.8 24.4 C56 26.2 67 26 75.6 24.2 C76.8 27.4 76 30.6 74.4 33.4 C77.8 43 78 54.2 76 65.6 C66.6 66.3 57.4 65.2 48 65.6 Z"
            fill="#F8F5EF"
          />
          <path
            d="M47 43.6 C56.8 42.8 66.8 44.4 77 43.5 C77.5 48 77.4 52.4 77.1 56.8 C66.8 57.6 56.8 56.2 46.8 57 C46.6 52.4 46.6 48 47 43.6 Z"
            fill="#F2B632"
          />
          <path
            d="M57 53 C58.6 49.6 60.4 48 62.4 47 M62 53.2 C63.2 50.8 64.8 49.2 67 48.2"
            strokeWidth="1.5"
          />
          <path
            d="M49 33.4 C57.4 35.4 66.4 35.2 74.4 33.4"
            stroke="#1F5C43"
            strokeWidth="2.25"
          />
        </g>
        {/* Boxes */}
        <g className="kx-ill-put" style={order(1)}>
          <path
            d="M90 41.4 C102.4 40.7 115 42 127.6 41.2 C128 49.4 127.4 57.4 127.7 65.6 C115 66.2 102.4 65.1 89.9 65.7 C89.5 57.6 90.3 49.6 90 41.4 Z"
            fill="#E6EFE9"
          />
          <path
            d="M104.4 41.2 C104.6 44.4 104.2 47.4 104.4 50.6 L113.2 50.5 C113 47.4 113.3 44.4 113.1 41.4"
            fill="#F8F5EF"
            strokeWidth="1.5"
          />
          <path
            d="M95.6 20.8 C103.6 20.2 112 21.4 120.2 20.7 C120.5 27.6 120 34.4 120.3 41.1 C112 41.7 103.8 40.6 95.5 41.1 C95.2 34.3 95.9 27.6 95.6 20.8 Z"
            fill="#FFFFFF"
          />
          <path
            d="M107.9 25.8 L107.9 36 M102.8 30.9 L113 30.9"
            stroke="#1F5C43"
            strokeWidth="2.5"
          />
        </g>
        {/* The place still empty */}
        <g
          className="kx-ill-put"
          style={order(2)}
          stroke="#8A8377"
          strokeWidth="1.5"
          strokeDasharray="2 3.5"
        >
          <path
            d="M151.4 27.4 C151.6 31.4 151 34.4 149.8 37 C147.6 40.2 143.6 42.2 143.6 47.2 C143.9 53.2 143.4 59.4 143.7 65.4 L167.3 65.4 C167.6 59.4 167.1 53.2 167.4 47.2 C167.4 42.2 163.4 40.2 161.2 37 C160 34.4 159.5 31.4 159.7 27.4 Z"
            fill="#FFF8E1"
          />
          <path d="M150 27.4 C153.6 26.9 157.4 27.8 161 27.3" />
        </g>
        {/* Can */}
        <g className="kx-ill-put" style={order(3)}>
          <path
            d="M182 42 C182.3 49.4 181.7 56.4 182 62.8 C183.4 67 204.4 67 205.8 62.8 C206.2 56.4 205.5 49.4 205.8 42 Z"
            fill="#F8F5EF"
          />
          <path
            d="M182 47.6 C187.6 50.8 200.4 50.8 205.8 47.6 L205.8 58.4 C200.4 61.6 187.6 61.6 182 58.4 Z"
            fill="#1F5C43"
          />
          <path
            d="M182 42 C182.4 37.6 205.4 37.6 205.8 42 C205.4 46.2 182.4 46.2 182 42 Z"
            fill="#E6EFE9"
          />
          <path
            d="M190.6 54.4 C192.8 55.2 195.2 55.2 197.4 54.3"
            stroke="#F2B632"
            strokeWidth="2"
          />
        </g>
        {/* Bottle */}
        <g className="kx-ill-put" style={order(4)}>
          <path
            d="M226.8 24.6 C227 28.8 226.6 31.8 225.4 34.4 C223.2 37.8 219.2 39.8 219.2 45 C219.5 52 219 58.8 219.3 65.6 C227 66.1 235 65.2 242.8 65.6 C243.1 58.8 242.6 52 242.9 45 C242.9 39.8 238.9 37.8 236.7 34.4 C235.5 31.8 235.1 28.8 235.2 24.6 Z"
            fill="#E6EFE9"
          />
          <path
            d="M219.3 47.4 C227 46.7 235 48 242.9 47.3 L242.9 59 C235 59.7 227 58.6 219.3 59.2 Z"
            fill="#FFFFFF"
            strokeWidth="1.5"
          />
          <path
            d="M225.2 18.6 C229 18.2 233 19 236.9 18.5 L236.7 24.6 C233 25 229 24.3 225.4 24.7 Z"
            fill="#2F4A7A"
          />
        </g>
        {/* Jar of sweets */}
        <g className="kx-ill-put" style={order(5)}>
          <path
            d="M259.4 33 C255.4 35.6 254.4 39.4 254.6 43.6 C254.9 50.6 254.3 58 254.7 63 C254.8 65.2 256 65.8 258 65.8 C268 65.3 278.4 66.2 288.4 65.7 C290.4 65.7 291.4 65 291.5 62.8 C291.9 56.4 291.3 50 291.6 43.6 C291.8 39.4 290.8 35.6 286.8 33 Z"
            fill="#FFFFFF"
          />
          <g fill="#F2B632" strokeWidth="1.25">
            <path d="M263 54.2 C266 54 267.6 56 267.5 58.6 C267.6 61.4 265.8 63 263 63 C260.2 63 258.5 61.2 258.6 58.6 C258.5 55.8 260.2 54.2 263 54.2 Z" />
            <path d="M273 55 C275.8 54.9 277.4 56.6 277.3 59 C277.4 61.6 275.8 63.1 273 63.1 C270.4 63.1 268.8 61.4 268.9 59 C268.8 56.6 270.4 55 273 55 Z" />
            <path d="M282.8 54 C285.8 53.9 287.5 55.8 287.4 58.5 C287.5 61.2 285.6 63 282.8 63 C280 63 278.4 61.2 278.5 58.5 C278.4 55.9 280 54 282.8 54 Z" />
            <path
              d="M268.2 46.6 C270.8 46.5 272.4 48.2 272.3 50.4 C272.4 52.8 270.8 54.3 268.2 54.3 C265.6 54.3 264.1 52.7 264.2 50.4 C264.1 48.2 265.6 46.6 268.2 46.6 Z"
              fill="#E6EFE9"
            />
            <path d="M278.2 46.4 C280.9 46.3 282.5 48 282.4 50.3 C282.5 52.7 280.9 54.2 278.2 54.2 C275.6 54.2 274 52.6 274.1 50.3 C274 48 275.6 46.4 278.2 46.4 Z" />
          </g>
          <path
            d="M257.8 27.4 C267.8 26.8 278.4 28 288.4 27.3 L288.2 33 C278.4 33.6 267.8 32.5 258 33.1 Z"
            fill="#1F5C43"
          />
        </g>
        {/* Counter */}
        <path d="M16 199 C120 197.8 232 200.2 336 198.8" />
      </g>

      {/* Libreta */}
      <g className="kx-ill-lean" style={{ transformOrigin: '170px 198px' }}>
        <g transform="rotate(-.9 172 198)">
          <path
            d="M97 103 C146 101.8 200 104.4 254 102.8 C255.4 134 254.4 166 255.2 197.4 C202 198.6 150 197 98 198.2 Z"
            fill="#EFECE5"
            stroke="#1C1B18"
            strokeWidth="1.5"
            transform="rotate(1.2 172 197)"
          />
          <path
            d="M92 100 C144 98.9 200 101.2 252 100 C252.8 132 251.8 164.6 252.6 197 C200 198.2 144 196.6 91.6 197.8 C91 165 92.4 132.4 92 100 Z"
            fill="#FFFFFF"
            stroke="#1C1B18"
            strokeWidth="1.75"
          />
          <path
            d="M93 108.6 C145 107.7 200 109.8 251.4 108.7 L251.6 131 C200 131.9 145 130 92.9 131 Z"
            fill="#E6EFE9"
          />
          <path
            d="M92.8 148 C146 147.2 200 148.8 251.6 147.9 M92.6 164 C146 163.2 200 164.8 251.8 163.9 M92.4 180 C146 179.2 200 180.8 252 179.9"
            stroke="#DCD6CA"
            strokeWidth="1.25"
          />
          <path
            d="M92.4 131.2 C146 130.3 200 132.1 251.8 131.1 M145.4 108.4 C146 138 144.8 167 145.4 196.8 M198.6 108.8 C198 138 199.2 167 198.6 197"
            stroke="#1C1B18"
            strokeWidth="1.25"
          />
          <path d={LIBRETA_RINGS} stroke="#1C1B18" strokeWidth="1.5" />
          <g textAnchor="middle">
            <text className="kx-ill-word" style={order(0)} x="119" y="126">
              Entró
            </text>
            <text className="kx-ill-word" style={order(1)} x="172" y="126">
              Salió
            </text>
            <text className="kx-ill-word" style={order(2)} x="225" y="126">
              Quedó
            </text>
          </g>
        </g>
      </g>

      {/* Tinto */}
      <g stroke="#B5AD9F" strokeWidth="1.75">
        {STEAM_REST.map((d, i) => (
          <path key={d} data-part={`steam-${i}`} d={d} />
        ))}
      </g>
      <g
        className="kx-ill-put"
        style={order(3)}
        stroke="#1C1B18"
        strokeWidth="1.75"
      >
        <path d="M65.4 172.6 C74.4 169.6 77.6 183.6 63.4 185.8" />
        <path
          d="M34.4 168.6 C34.2 181 37.4 194.6 50 194.8 C62.8 194.6 66 181 65.8 168.6 Z"
          fill="#FFFFFF"
        />
        <path
          d="M34.4 168.6 C35 163.9 65.2 163.9 65.8 168.6 C65.2 173 35 173 34.4 168.6 Z"
          fill="#7A4B00"
        />
        <path
          d="M28.6 195.4 C38 199.6 62 199.6 71.6 195.2 C66 194.4 34 194.4 28.6 195.4 Z"
          fill="#E6EFE9"
        />
      </g>

      {/* Ball of pita */}
      <g
        className="kx-ill-put"
        style={order(4)}
        stroke="#7A4B00"
        strokeWidth="1.5"
      >
        <path
          d="M316 176 C323.2 175.7 327.6 180.6 327.4 187 C327.5 193.8 322.8 198.4 316 198.4 C309 198.5 304.5 193.8 304.6 187 C304.5 180.4 309 175.9 316 176 Z"
          fill="#F2B632"
        />
        <path
          d="M306.4 181 C313 182.4 321.4 188.6 324.4 195 M309.6 177.6 C317 179.4 324.6 185 327 190.6 M305 189.6 C310 190.6 315.4 194.2 317.8 198.2 M306.6 194 C310.4 186.6 317 180 323.6 178.6"
          strokeWidth="1.25"
        />
        <path d="M326.8 191 C333 192.6 331 198.2 339.6 197.4" />
      </g>

      {/* Pencil on its pita */}
      <g className="kx-ill-fade">
        <g data-part="string">
          <path
            d="M281 74 C279.8 86 282.4 98 281 111"
            stroke="#1F5C43"
            strokeWidth="2"
          />
          <g data-part="pencil">
            <g stroke="#1C1B18" strokeWidth="1.5">
              <path
                d="M276.6 121 C279.4 120.6 282.4 121.3 285.4 120.9 C285.9 135 285.2 150 285.6 164.4 L281.2 175.6 L276.5 164.6 C276.2 150 277 135.4 276.6 121 Z"
                fill="#F2B632"
              />
              <path
                d="M276.5 164.6 C278 162.9 279.6 165.8 281 164 C282.6 162.6 284 165.4 285.6 164.4 L281.2 175.6 Z"
                fill="#F8F5EF"
              />
              <path
                d="M279.6 171.6 L281.2 175.6 L282.8 171.4"
                fill="#1C1B18"
              />
              <path
                d="M279.9 125.4 C280.2 137.6 279.6 149.6 279.9 161"
                strokeWidth="1"
              />
            </g>
            <g transform="translate(281 115)">
              <Knot />
            </g>
            <path
              data-part="pencil-hit"
              d="M281 112 L281 172"
              stroke="transparent"
              strokeWidth="40"
              strokeLinecap="butt"
              pointerEvents="stroke"
            />
          </g>
        </g>
      </g>
    </svg>
  )
}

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

/** The kárdex could not load: the call does not go through because the pita broke. */
export function ErrorKardexIllustration() {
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
      width="236"
      height="122"
      viewBox="0 0 236 122"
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

      {/* The other side: the libretas with the kárdex, and a can that hears nothing */}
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

/* ---------- No match for the filters ---------- */

/** The same libreta: a strip looks through its lines and finds nothing to stay on. */
export function NoMatchKardexIllustration() {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="132"
      height="92"
      viewBox="0 0 132 92"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="kx-ill"
    >
      <g className="kx-ill-lean" style={{ transformOrigin: '66px 86px' }}>
        <path
          d="M22 13 C50 12.2 82 13.8 110 12.9 C110.6 37 109.8 61 110.4 85 C82 85.9 50 84.6 21.8 85.4 C21.4 61 22.4 37 22 13 Z"
          fill="#FFFFFF"
          stroke="#1C1B18"
          strokeWidth="1.75"
        />
        <path
          d="M22.8 20.6 C52 19.9 82 21.3 109.4 20.6 L109.6 31 C82 31.7 52 30.4 22.7 31 Z"
          fill="#E6EFE9"
        />
        <path
          d="M22.4 31.2 C52 30.5 82 31.9 109.8 31.2 M52 20.6 C52.4 42 51.7 63 52 85 M81 20.6 C80.6 42 81.3 63 81 85.2"
          stroke="#1C1B18"
          strokeWidth="1.25"
        />
        <path
          d="M34 16.6 C32 16.4 31.8 8.4 34.2 8.2 C36.4 8.2 36 12.4 35.6 13.8 M55 16.6 C53 16.4 52.8 8.4 55.2 8.2 C57.4 8.2 57 12.4 56.6 13.8 M76 16.6 C74 16.4 73.8 8.4 76.2 8.2 C78.4 8.2 78 12.4 77.6 13.8 M97 16.6 C95 16.4 94.8 8.4 97.2 8.2 C99.4 8.2 99 12.4 98.6 13.8"
          stroke="#1C1B18"
          strokeWidth="1.5"
        />
        <path
          d="M29 49.2 L44 49 M59 49.1 L73 49.2 M88 49 L102 49.2 M29 70.6 L44 70.4 M59 70.5 L73 70.6 M88 70.4 L102 70.6"
          stroke="#DCD6CA"
          strokeWidth="2"
        />
      </g>
      <g className="kx-ill-scan">
        <path
          d="M10 41 C46 40.2 86 41.8 122 41 L122 57 C86 57.8 46 56.4 10 57.2 Z"
          fill="#FFF8E1"
          stroke="#8A8377"
          strokeWidth="1.5"
          strokeDasharray="2 3.5"
        />
        <g stroke="#1F5C43" strokeWidth="2.25">
          <path
            className="kx-ill-ask"
            pathLength={1}
            d="M61.8 46.6 C62.2 44.6 64 43.6 66.2 43.8 C68.6 44 70 45.6 69.6 47.6 C69.2 49.4 66.2 49.6 66.2 51.8"
          />
          <path className="kx-ill-ask-dot" d="M66.2 54.6 L66.25 54.7" />
        </g>
      </g>
    </svg>
  )
}
