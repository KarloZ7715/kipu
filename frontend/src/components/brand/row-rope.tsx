import { Knot } from '@/components/brand/kipu-svgs'

const looseRope = (w: number, h: number) => {
  const b = h - 4.4
  return `M4 ${b} C${w * 0.3} ${b - 1.2} ${w * 0.6} ${b + 1.2} ${w - 36} ${b - 0.2} C${w - 24} ${b - 0.6} ${w - 20} ${b - 8} ${w - 25.4} ${b - 8.4} C${w - 31} ${b - 8.7} ${w - 30.4} ${b} ${w - 19} ${b + 0.2} C${w - 13} ${b + 0.3} ${w - 8} ${b - 0.4} ${w - 4} ${b - 1.2}`
}

const tiedRope = (w: number, h: number) =>
  `M14 ${h - 3.6} C${w * 0.35} ${h - 2.6} ${w * 0.65} ${h - 4.6} ${w - 17} ${h - 3.4} C${w - 8} ${h - 3.6} ${w - 6} ${h - 9.5} ${w - 6.5} ${h / 2} C${w - 6} 9.5 ${w - 8} 4.2 ${w - 17} 4 C${w * 0.65} 2.8 ${w * 0.35} 4.8 14 3.6 C6 3.6 3 8 3.2 ${h / 2} C3 ${h - 8.5} 6 ${h - 3.6} 14 ${h - 3.6} Z`

export function RowRope({ w, h }: { w: number; h: number }) {
  if (!w) return null
  const tied = tiedRope(w, h)
  return (
    <svg
      aria-hidden="true"
      className="row-rope"
      width={w}
      height={h}
      fill="none"
      stroke="#1F5C43"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path className="rope-fill" d={tied} fill="#FFF8E1" stroke="none" />
      <path className="rope-loose" pathLength={1} d={looseRope(w, h)} />
      <path className="rope-tied" pathLength={1} d={tied} />
      <g transform={`translate(${w - 6.5} ${h / 2})`}>
        <Knot />
      </g>
    </svg>
  )
}
