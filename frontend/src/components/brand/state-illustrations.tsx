import type { CSSProperties } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

const order = (i: number) => ({ '--i': i }) as CSSProperties

/**
 * No access for this role: the ledger is put away, tied with pita, and its key hangs on the
 * wall. The tag asks politely.
 */
export function RestrictedAccessIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Ledger */}
      <g className="kx-ill-put" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M58 26 C98 25 140 27.2 181 26 C184.4 26.2 186 28 186 31 C186.6 73 185.6 115 186.1 156 C186 158.6 184.6 159.7 182 159.7 C140 160.4 98 159 58 159.8 Z" fill="#FFFFFF" />
        <path d="M182.2 34 C182.6 74 181.8 114 182.2 152" stroke="#DCD6CA" strokeWidth={1.5} />
        <path d="M54 21.4 C93 20.4 133 22.5 172 21.3 C175.4 21.4 177 23 177 26.4 C177.6 69 176.6 112 177.1 154.6 C177 158 175.4 159.6 172 159.6 C133 160.4 93 158.9 54 159.8 C50.6 159.8 49 158 49 154.8 C48.4 112 49.6 69 49 26.4 C49 23.2 50.6 21.4 54 21.4 Z" fill="#E6EFE9" />
        <path d="M54 21.4 L69 21.2 C69.6 67 68.6 113 69.1 159.6 L54 159.8 C50.6 159.8 49 158 49 154.8 C48.4 112 49.6 69 49 26.4 C49 23.2 50.6 21.4 54 21.4 Z" fill="#1F5C43" />
        <path d="M155 21.4 L172 21.3 C175.4 21.4 177 23 177 26.4 L177 43.2 C170 35.6 162.8 28.4 155 21.4 Z M177.1 137.4 L177.1 154.6 C177 158 175.4 159.6 172 159.6 L155 159.7 C162.8 152.6 170 145.2 177.1 137.4 Z" fill="#1F5C43" />
      </g>

      {/* Pita around it, both ways, and the knot */}
      <g stroke="#1F5C43" strokeWidth={2.5}>
        <path className="st-tie" pathLength={1} style={order(0)} d="M49 65.4 C80 67.4 146 63.2 177 65.2 M49 71 C80 72.8 146 69 177 71.2" />
        <path className="st-tie" pathLength={1} style={order(0)} d="M49.4 65.4 C56 65.8 62 66 69 66 M49.4 71 C56 71.4 62 71.6 69 71.6" stroke="#E6EFE9" />
        <path className="st-tie" pathLength={1} style={order(1)} d="M123.4 21.6 C121.8 52 125 118 123 159.6" />
      </g>
      <g className="st-knot">
        <g transform="translate(123.2 68) scale(1.6)">
          <Knot />
        </g>
      </g>

      {/* Tag */}
      <g className="st-show" transform="rotate(-3 123 76)">
        <g className="pc-swing st-tag">
          <path d="M123 76 C122.4 82 123.4 87 123 93" stroke="#1F5C43" strokeWidth={2} />
          <path d="M82.6 98.4 C96 97.8 109 98.8 117 88.4 C120 85.2 126 85.2 129 88.4 C137 98.8 150 97.9 163.4 98.3 C165.6 98.4 166.6 99.4 166.6 101.6 C167 109.4 166.4 117 166.7 124.6 C166.7 126.8 165.6 127.8 163.4 127.8 C136.6 128.5 109.4 127.2 82.6 127.9 C80.4 127.9 79.4 126.8 79.4 124.6 C79 117 79.7 109.4 79.4 101.6 C79.4 99.5 80.4 98.5 82.6 98.4 Z" fill="#FFF8E1" stroke="#1C1B18" strokeWidth={1.75} />
          <path d="M123 89.6 C124.8 89.5 125.8 90.6 125.7 92.2 C125.8 93.9 124.7 94.8 123 94.8 C121.3 94.9 120.2 93.8 120.3 92.2 C120.2 90.6 121.3 89.6 123 89.6 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.25} />
          <text className="kx-ill-word" style={{ ...order(3), fontSize: 19 }} x="123" y="119" textAnchor="middle">
            Con permiso
          </text>
        </g>
      </g>

      {/* The key, within sight, on its own nail */}
      <g className="pc-swing st-key">
        <path d="M224 37 C219.4 43 216.8 49.4 219.4 56.6 M224 37 C228.6 43 231 49.4 228.6 56.6" stroke="#1F5C43" strokeWidth={2} />
        <path d="M224 51.6 C232 51.4 237.4 56.8 237.3 64.6 C237.4 71.2 233.8 76 228 77.6 L228.2 96.4 L236.4 96.3 L236.5 102.4 L231.8 102.5 L231.9 106.6 L236.6 106.5 L236.7 112.8 L228.3 112.9 C228.4 117.6 219.8 117.7 219.8 113 L219.9 77.6 C214.2 76 210.7 71.2 210.7 64.8 C210.6 56.8 216 51.6 224 51.6 Z M224 58.4 C219.8 58.4 217.3 61 217.3 64.8 C217.3 68.6 219.8 71.2 224 71.2 C228.2 71.2 230.7 68.6 230.7 64.7 C230.7 61 228.2 58.4 224 58.4 Z" fill="#F2B632" fillRule="evenodd" stroke="#1C1B18" strokeWidth={1.75} />
      </g>
      <path d="M224 33.6 C225.8 33.5 226.8 34.6 226.7 36.2 C226.8 38 225.7 38.9 224 38.9 C222.3 39 221.2 37.9 221.3 36.2 C221.2 34.6 222.3 33.6 224 33.6 Z" fill="#1C1B18" stroke="#1C1B18" strokeWidth={1.75} />
    </svg>
  )
}

const SLATS = [
  'M0 0 C21 -.8 43 .9 64 0 L64.2 12 C43 12.7 21 11.4 -.1 12.1 Z',
  'M0 16 C21 15.2 43 16.9 64 16 L64.2 28 C43 28.7 21 27.4 -.1 28.1 Z',
  'M0 32 C21 31.2 43 32.9 64 32 L64.2 44 C43 44.7 21 43.4 -.1 44.1 Z',
]

/** One wooden crate; its tag hangs from the top slat and has no name yet. */
function Crate({ x, i, slat, tag }: { x: number; i: number; slat: string; tag: string }) {
  return (
    <g transform={`translate(${x} 115.4)`}>
      <g stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M2 2 L62 2 L62 42 L2 42 Z" fill="#1C1B18" stroke="none" />
        {SLATS.map((d) => (
          <path key={d} d={d} fill={slat} />
        ))}
        <path d="M5.6 6 L5.7 6.1 M58.4 6 L58.5 6.1 M5.6 38 L5.7 38.1 M58.4 38 L58.5 38.1" strokeWidth={2.5} />
      </g>
      <g className="pc-swing st-crate-tag" style={{ '--a': i % 2 ? '-11deg' : '11deg' } as CSSProperties}>
        <path d="M32 5.6 C31.6 9 32.4 12 32 15.4" stroke="#1F5C43" strokeWidth={2} />
        <path d="M32 12 C36.6 13.8 40.8 16.2 45 19 C45.4 24.6 44.8 30.4 45.1 36 C36.4 36.6 27.6 35.5 18.9 36.1 C18.6 30.4 19.3 24.6 19 19 C23.2 16 27.4 13.8 32 12 Z" fill={tag} stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M32 16.8 L32.1 16.9" stroke="#1C1B18" strokeWidth={3} />
        <path d="M25 27.6 C29.6 27.1 34.4 28.1 39 27.6" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
      </g>
    </g>
  )
}

/** Catalog without categories: the goods are already sorted in crates, the tags have no name. */
export function EmptyCategoriesIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="124" viewBox="0 48 272 124" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />
      <g stroke="#1C1B18" strokeWidth={1.75}>
        {/* Drinks */}
        <g className="st-drop" style={order(0)}>
          <path d="M39.6 74 C39.8 79 39.4 83 38.2 86.4 C36.4 90.6 33.4 93 33.4 99 L33.6 126 L56.4 126 L56.6 99 C56.6 93 53.6 90.6 51.8 86.4 C50.6 83 50.2 79 50.4 74 Z" fill="#1F5C43" />
          <path d="M33.5 98.6 C41 98 49 99.2 56.5 98.5 L56.5 111 C49 111.6 41 110.5 33.5 111.1 Z" fill="#F8F5EF" strokeWidth={1.5} />
          <path d="M38.6 68.4 C42.8 67.9 47.2 68.9 51.4 68.4 L51 74 C47.2 74.4 42.8 73.6 39 74.1 Z" fill="#F2B632" />
          <path d="M66 82 C66.2 86 65.8 89 64.8 91.6 C63.4 95 61 97 61 101.6 L61.2 126 L80.6 126 L80.8 101.6 C80.8 97 78.4 95 77 91.6 C76 89 75.6 86 75.8 82 Z" fill="#E6EFE9" />
          <path d="M65 76.6 C69 76.2 72.8 77 76.8 76.6 L76.4 82 C72.8 82.4 69 81.6 65.4 82.1 Z" fill="#1F5C43" />
        </g>
        {/* Pantry */}
        <g className="st-drop" style={order(1)}>
          <path d="M111 126 C110.4 112 110.6 99 112.2 87.4 C110.8 84.6 110.6 81.8 111.4 79 C118.4 80.6 127 80.4 134 78.8 C135 81.8 134.4 84.8 133 87.4 C135 99 135.2 112 134.6 126 Z" fill="#F8F5EF" />
          <path d="M112.2 87.4 C119 89 126.4 88.9 133 87.4" stroke="#1F5C43" strokeWidth={2.25} />
          <path d="M111 98 C119 97.3 127 98.6 134.6 97.9 L134.8 110 C127 110.6 119 109.4 110.8 110.1 Z" fill="#F2B632" strokeWidth={1.5} />
          <path d="M141 93 C147.4 91 156.4 91 162.8 93 L162.9 126 L141 126 Z" fill="#FFFFFF" />
          <path d="M141 93 C141 89.4 162.8 89.4 162.8 93 C162.8 96.6 141 96.6 141 93 Z" fill="#E6EFE9" />
          <path d="M141 101 C147.6 103.4 156.2 103.4 162.8 101 L162.9 126 L141 126 Z" fill="#1F5C43" strokeWidth={1.5} />
        </g>
        {/* Hardware */}
        <g className="st-drop" style={order(2)}>
          <path d="M203.4 82 L211.2 81.9 L212 126 L203 126 Z" fill="#F8F5EF" />
          <path d="M194.6 72 C199 70 206 69.8 213 70.2 L221.4 70 L221.6 82 L213 81.8 C206 82.2 201.6 81.6 199.6 77.6 C198.4 75.2 196.6 73.6 194.6 72 Z" fill="#E6EFE9" />
          <path d="M229.4 78.4 C232 79.6 234 77.6 236.6 78.6 C239.6 79.8 241.6 77.4 245 78.4 C245.8 84 245.4 89 245.2 94 L229.4 94.1 C229 89 228.8 84 229.4 78.4 Z" fill="#F8F5EF" />
          <path d="M234.6 82.6 L234.4 89.4 M239.8 82.6 L240 89.4" strokeWidth={1.25} />
          <path d="M229 94 C234.4 93.6 240 94.4 245.6 94 L245.4 102 C240 102.4 234.4 101.6 229.2 102.1 Z" fill="#F2B632" />
          <path d="M234 102 C234.6 110 233.6 118 233.8 126 L241 126 C241 118 240.2 110 240.8 102.2 Z" fill="#1F5C43" />
        </g>
      </g>
      <Crate x={24} i={0} slat="#F8F5EF" tag="#FFF8E1" />
      <Crate x={104} i={1} slat="#F8F5EF" tag="#FFF8E1" />
      <Crate x={184} i={2} slat="#F8F5EF" tag="#FFF8E1" />
    </svg>
  )
}
