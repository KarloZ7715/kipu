/* ---------- Motion runtime: refs and SVG attributes only, no React renders ---------- */

export type Scene = {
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
export function playWhileVisible(svg: SVGSVGElement, scene: Scene): () => void {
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

export const between = (min: number, max: number) => min + Math.random() * (max - min)
export const clamp = (v: number, min: number, max: number) =>
  Math.min(max, Math.max(min, v))
export const easeOut = (t: number) => 1 - (1 - t) ** 3

/**
 * The draft in the shop: a slow random drift plus a stray gust every few seconds.
 * Nothing in it is periodic, so whatever hangs in it never repeats a cycle.
 */
export function createAir() {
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

export type Point = { x: number; y: number }

export const fixed = (n: number) => n.toFixed(2)

/** Smooth path through points, with the same soft joints as the hand-drawn strokes. */
export function smoothPath(points: ReadonlyArray<Point>): string {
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

export function getPart<T extends SVGElement>(svg: SVGSVGElement, name: string): T {
  return svg.querySelector<T>(`[data-part="${name}"]`)!
}
