import type { CSSProperties } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

const order = (i: number) => ({ '--i': i }) as CSSProperties

/** Bottle standing on its base line. */
function Bottle({ x, y }: { x: number; y: number }) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <path d="M5.6 -43 C5.7 -38 5.4 -35 4.4 -32 C2.6 -28.6 .4 -26.6 .4 -21.6 C.7 -14.4 .2 -7.2 .5 0 L16.7 0 C17 -7.2 16.5 -14.4 16.8 -21.6 C16.8 -26.6 14.6 -28.6 12.8 -32 C11.8 -35 11.5 -38 11.6 -43 Z" fill="#1F5C43" />
      <path d="M.4 -20 C6 -20.5 11.4 -19.5 16.8 -20 L16.8 -8.6 C11.4 -8.1 6 -9.1 .4 -8.6 Z" fill="#F8F5EF" strokeWidth={1.5} />
      <path d="M4.8 -48.6 C7.4 -49 10 -48.2 12.4 -48.7 L12.2 -43 C10 -42.6 7.4 -43.4 5 -42.9 Z" fill="#F2B632" />
    </g>
  )
}

/** Half-pound bag of coffee with its top folded. */
function CoffeeBag({ x, y }: { x: number; y: number }) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <path d="M1.2 -35 C.7 -23 1.3 -11 .6 0 C8.6 .4 16.6 -.5 25.4 0 C24.7 -11 25.3 -23 24.8 -35 Z" fill="#F2B632" />
      <path d="M.6 -41.4 C8.6 -41.9 17 -40.9 25.4 -41.4 L24.8 -34.6 C17 -34.1 8.6 -35.1 1.2 -34.6 Z" fill="#FFFFFF" />
      <path d="M13 -26.4 C17.6 -26.5 20.4 -22.6 20.3 -17.6 C20.4 -12.4 17.4 -8.8 13 -8.8 C8.6 -8.7 5.6 -12.4 5.7 -17.6 C5.6 -22.6 8.6 -26.4 13 -26.4 Z" fill="#F8F5EF" strokeWidth={1.5} />
      <path d="M14.4 -22.4 C10.6 -19.6 15.4 -16 11.8 -12.8" stroke="#1F5C43" strokeWidth={2} />
    </g>
  )
}

/** Can with its base on y; `height` runs to the middle of the lid. A pile steps by height - 2.7. */
function Can({ x, y, width: w, height: h, label, mark }: { x: number; y: number; width: number; height: number; label: string; mark: string }) {
  const l = 0.4
  const r = w - 0.4
  return (
    <g transform={`translate(${x} ${y})`}>
      <path d={`M${l} ${-h} L${l} -2.7 C${l + 2} .9 ${r - 2} .9 ${r} -2.7 L${r} ${-h} Z`} fill="#F8F5EF" />
      <path d={`M${l} ${5.4 - h} C${l + 2} ${9 - h} ${r - 2} ${9 - h} ${r} ${5.4 - h} L${r} -6.6 C${r - 2} -3 ${l + 2} -3 ${l} -6.6 Z`} fill={label} strokeWidth={1.5} />
      <path d={`M${l} ${-h} C${l + 0.6} ${-h - 3.6} ${r - 0.6} ${-h - 3.6} ${r} ${-h} C${r - 0.6} ${3.6 - h} ${l + 0.6} ${3.6 - h} ${l} ${-h} Z`} fill="#E6EFE9" />
      <path d={`M${w * 0.32} ${1.6 - h / 2} C${w * 0.44} ${2.2 - h / 2} ${w * 0.56} ${2.2 - h / 2} ${w * 0.68} ${1.5 - h / 2}`} stroke={mark} strokeWidth={2} />
    </g>
  )
}

/** Pencil with its tip on (0, 0) and its body straight up. */
function Pencil({ length }: { length: number }) {
  return (
    <g stroke="#1C1B18" strokeWidth={1.5}>
      <path d={`M-4.5 ${-length} C-1.6 ${-length - 0.4} 1.5 ${-length + 0.3} 4.4 ${-length - 0.1} C4.8 ${-length * 0.65} 4.2 ${-length * 0.35} 4.5 -11.2 L0 0 L-4.5 -11 C-4.8 ${-length * 0.35} -4.2 ${-length * 0.65} -4.5 ${-length} Z`} fill="#F2B632" />
      <path d="M-4.5 -11 C-3 -12.7 -1.4 -9.8 0 -11.6 C1.6 -13 3 -10.2 4.5 -11.2 L0 0 Z" fill="#F8F5EF" />
      <path d="M-1.6 -4 L0 0 L1.6 -4.1 Z" fill="#1C1B18" />
      <path d={`M-1.2 ${-length + 4} L-1.1 -15`} strokeWidth={1} />
    </g>
  )
}

const TICKS = [
  'M60.4 81 C61.8 82 63 83.3 64 84.8 C66 81.6 68.4 79 71.4 76.8',
  'M128.4 81 C129.8 82 131 83.3 132 84.8 C134 81.6 136.4 79 139.4 76.8',
  'M197.4 81 C198.8 82 200 83.3 201 84.8 C203 81.6 205.4 79 208.4 76.8',
]

/**
 * Nothing negative and nothing running out: every product is in its row and checked, so the
 * ledger can stay closed while the tinto is still hot.
 */
export function AllStockHealthyIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Shelf */}
      <g stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M38 73 L38.3 92 M38.2 89.4 C43.6 86 47.4 80.6 48.4 74 M234 73 L233.7 92 M233.8 89.4 C228.4 86 224.6 80.6 223.6 74" strokeWidth={1.5} />
        <path d="M22 65.8 C98 65 174 66.7 250 65.8 L250.1 73.4 C174 74.2 98 72.6 21.9 73.5 Z" fill="#F8F5EF" />
      </g>

      {/* Goods, each in its row */}
      <g stroke="#1C1B18" strokeWidth={1.75}>
        <g className="kx-ill-put" style={order(0)}>
          <Bottle x={36} y={65.6} />
          <Bottle x={57} y={65.6} />
          <Bottle x={78} y={65.6} />
        </g>
        <g className="kx-ill-put" style={order(1)}>
          <CoffeeBag x={106} y={65.6} />
          <CoffeeBag x={135} y={65.6} />
        </g>
        <g className="kx-ill-put" style={order(2)}>
          <Can x={170} y={65.6} width={20} height={36} label="#1F5C43" mark="#F2B632" />
          <Can x={192} y={65.6} width={20} height={36} label="#1F5C43" mark="#F2B632" />
          <Can x={214} y={65.6} width={20} height={36} label="#1F5C43" mark="#F2B632" />
        </g>
      </g>

      {/* Shelf labels, all checked */}
      <path d="M54 71.6 C61.8 71.2 69.6 72 77.4 71.6 L77.5 89 C69.6 89.4 61.8 88.6 53.9 89 Z M122 71.6 C129.8 71.2 137.6 72 145.4 71.6 L145.5 89 C137.6 89.4 129.8 88.6 121.9 89 Z M191 71.6 C198.8 71.2 206.6 72 214.4 71.6 L214.5 89 C206.6 89.4 198.8 88.6 190.9 89 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.5} />
      {TICKS.map((d, i) => (
        <path key={d} className="iv-tick" pathLength={1} style={order(i)} d={d} stroke="#1F5C43" strokeWidth={2.25} />
      ))}

      {/* Ledger, closed */}
      <g className="kx-ill-put" style={order(4)}>
        <path d="M64 104.6 C92 103.8 122 105.5 150.6 104.6 C152.6 104.7 153.6 105.8 153.6 107.8 C154 123.6 153.3 140 153.7 156.4 C153.7 158.6 152.6 159.7 150.4 159.7 L64 159.8 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M150.2 110 C150.6 125 149.9 140 150.2 154.6" stroke="#DCD6CA" strokeWidth={1.5} />
        <path d="M58.4 100.6 C86.4 99.8 115 101.5 143 100.6 C145.4 100.7 146.4 101.8 146.4 104 C146.8 121.4 146.1 138.8 146.5 156.2 C146.4 158.6 145.4 159.6 143 159.6 C115 160.4 86.4 158.9 58.4 159.8 C56 159.8 55 158.6 55 156.4 C54.6 138.8 55.4 121.4 55 104 C55 101.8 56 100.7 58.4 100.6 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M66.4 101 C66.8 120.4 66 140 66.4 159.2" stroke="#1C1B18" strokeWidth={1.5} />
        <path d="M76.4 113.4 C91 112.8 106 114.1 121 113.4 C121.4 122 120.8 130.6 121.1 139 C106 139.6 91 138.4 76.3 139 C76 130.6 76.8 122 76.4 113.4 Z" fill="#F8F5EF" stroke="#1C1B18" strokeWidth={1.5} />
        <path d="M133.4 101 C133 120.4 133.9 140 133.5 159.4" stroke="#F2B632" strokeWidth={2.5} />
        <text className="kx-ill-word" style={{ ...order(0), fontSize: 23 }} x="98.6" y="133" textAnchor="middle">
          Kipu
        </text>
      </g>

      {/* Tinto */}
      <g stroke="#B5AD9F" strokeWidth={1.75}>
        <path className="iv-steam" style={order(0)} d="M191.4 122 C188 117.6 194.8 114 191.6 108.2" />
        <path className="iv-steam" style={order(1)} d="M198 119.6 C194.4 114.2 201.8 109.6 198 102.2" />
        <path className="iv-steam" style={order(2)} d="M204.6 122 C201.2 117.6 207.8 114.2 204.8 109" />
      </g>
      <g className="kx-ill-put" style={order(5)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M213.2 133.6 C222.2 130.6 225.4 144.6 211.2 146.8" />
        <path d="M182.2 129.6 C182 142 185.2 155.6 197.8 155.8 C210.6 155.6 213.8 142 213.6 129.6 Z" fill="#FFFFFF" />
        <path d="M182.2 129.6 C182.8 124.9 213 124.9 213.6 129.6 C213 134 182.8 134 182.2 129.6 Z" fill="#7A4B00" />
        <path d="M176.4 156.4 C185.8 160.6 209.8 160.6 219.4 156.2 C213.8 155.4 181.8 155.4 176.4 156.4 Z" fill="#E6EFE9" />
      </g>
    </svg>
  )
}

/**
 * No product has a minimum yet: a pencil marks how low the shelf may go, and the label on the
 * rail waits for the number.
 */
export function NoMinimumsIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Goods */}
      <g stroke="#1C1B18" strokeWidth={1.75}>
        <g className="kx-ill-put" style={order(0)}>
          <Can x={36} y={99.8} width={28} height={22} label="#F2B632" mark="#1C1B18" />
          <Can x={36} y={80.5} width={28} height={22} label="#F2B632" mark="#1C1B18" />
          <Can x={36} y={61.2} width={28} height={22} label="#F2B632" mark="#1C1B18" />
        </g>
        <g className="kx-ill-put" style={order(1)}>
          <path d="M83.8 32 C84 38 83.6 43 82.4 47 C80 52 76 55 76 61.6 C76.3 74.4 75.8 87 76.1 99.8 L100.3 99.8 C100.6 87 100.1 74.4 100.4 61.6 C100.4 55 96.4 52 94 47 C92.8 43 92.4 38 92.6 32 Z" fill="#E6EFE9" />
          <path d="M76.1 76 C84 75.4 92.4 76.6 100.3 76 L100.3 92 C92.4 92.6 84 91.4 76.1 92 Z" fill="#FFFFFF" strokeWidth={1.5} />
          <path d="M82.6 25.4 C86.4 24.9 90.2 25.9 93.8 25.4 L93.4 32 C90.2 32.4 86.4 31.6 83 32.1 Z" fill="#1F5C43" />
        </g>
        <g className="kx-ill-put" style={order(2)}>
          <path d="M112.4 99.8 C111.4 84 111.8 69 114 56.6 C112.4 53.6 112.2 50.8 113 47.6 C121.4 49.4 132.6 49.4 141 47.4 C142 50.8 141.6 53.6 140 56.6 C142.4 69 142.8 84 141.8 99.8 C132 100.4 122 99.3 112.4 99.8 Z" fill="#F8F5EF" />
          <path d="M112 76.4 C122 75.7 132.4 77 142.3 76.3 L142.4 91.6 C132.4 92.3 122 91.1 111.9 91.8 Z" fill="#F2B632" strokeWidth={1.5} />
          <path d="M114 56.6 C122.4 58.6 131.6 58.5 140 56.6" stroke="#1F5C43" strokeWidth={2.25} />
        </g>
        <g className="kx-ill-put" style={order(3)}>
          <Can x={154} y={99.8} width={28} height={22} label="#FFFFFF" mark="#F2B632" />
          <Can x={154} y={80.5} width={28} height={22} label="#FFFFFF" mark="#F2B632" />
        </g>
      </g>

      {/* Shelf: board, price rail and sides; the left side is notched like a ruler */}
      <g stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M22 100 C98 99 174 101.2 250 99.9 L250.2 109 C174 110 98 108 21.9 109.1 Z" fill="#F8F5EF" />
        <path d="M22 109 C98 108.2 174 110 250 109 L250.1 121 C174 121.9 98 119.9 21.9 121.1 Z" fill="#1F5C43" />
        <path d="M15.4 24 C15.6 20.6 24.8 20.6 25 24 C25.4 69 24.8 114 25.2 159.7 L15.2 159.8 C14.9 114 15.7 69 15.4 24 Z M247.4 24 C247.6 20.6 256.8 20.6 257 24 C257.4 69 256.8 114 257.2 159.8 L247.2 159.9 C246.9 114 247.7 69 247.4 24 Z" fill="#F8F5EF" />
        <path d="M25 34.4 L21 34.4 M25 45.4 L19.6 45.4 M25 56.4 L21 56.4 M25 78.4 L21 78.4 M25 89.4 L19.6 89.4" strokeWidth={1.25} />
      </g>

      {/* The minimum, being marked */}
      <path className="iv-level" d="M29 67.4 C82 66.6 138 68.2 191 67.4" stroke="#1F5C43" strokeWidth={2.5} strokeDasharray="5 5" />
      <path d="M16.6 67.4 L23.8 67.4" stroke="#F2B632" strokeWidth={2.5} />
      <g className="iv-mark">
        <g transform="translate(196 67.2) rotate(42)">
          <Pencil length={54} />
        </g>
      </g>

      {/* Its label, without a number yet */}
      <g className="pc-swing iv-tag">
        <path d="M136 114.6 C135.6 119 136.4 122 136 127" stroke="#F2B632" strokeWidth={2} />
        <path d="M89 123.4 C120 122.7 152 124.2 183 123.4 C185 123.5 186 124.4 186 126.4 C186.4 134.4 185.8 142.6 186.1 150.6 C186.1 152.6 185 153.6 183 153.6 C152 154.3 120 153 89 153.7 C87 153.7 86 152.6 86 150.6 C85.6 142.6 86.3 134.4 86 126.4 C86 124.4 87 123.5 89 123.4 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M136 126.6 L136.1 126.7" stroke="#1C1B18" strokeWidth={3} />
        <text className="kx-ill-word" style={{ ...order(0), fontSize: 20 }} x="118" y="146" textAnchor="middle">
          Mínimo
        </text>
        <path d="M149 131.6 C158 131.1 168 132.1 177.6 131.6 L177.7 147.4 C168 147.9 158 146.9 148.9 147.4 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
      </g>
      <path d="M136 112.4 C137.6 112.3 138.4 113.3 138.3 114.7 C138.4 116.2 137.5 117 136 117 C134.5 117.1 133.6 116.1 133.7 114.7 C133.6 113.3 134.5 112.4 136 112.4 Z" fill="#1C1B18" />
    </svg>
  )
}

/**
 * First physical count: the goods are listed on one page and the pita runs down the other,
 * with its first knot tied beside a count nobody has written yet.
 */
export function EmptyCountsIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Notebook */}
      <g className="kx-ill-put" style={order(0)}>
        <path d="M32.6 25.4 C90 24.3 152 26.5 211.4 25.3 C212.2 70 211.2 115 211.8 159.4 C152 160.2 90 158.8 32.2 159.7 C31.6 115 33 70 32.6 25.4 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M122 27.4 C102 19.4 66 18.8 38.6 23.4 C38 67 39 110 38.4 152.4 C66 148.2 102 148.6 122 156 C142 148.6 178 148.2 205.8 152.2 C205.2 110 206.4 67 205.8 23.2 C178 18.8 142 19.4 122 27.4 Z" fill="#FFFFFF" />
        <path d="M38.6 23.4 C66 18.8 102 19.4 122 27.4 L122 52.4 C102 44.4 66 43.8 38.5 48.2 Z M122 27.4 C142 19.4 178 18.8 205.8 23.2 L205.8 48 C178 43.8 142 44.4 122 52.4 Z" fill="#E6EFE9" />
        <path d="M38.5 48.2 C66 43.8 102 44.4 122 52.4 C142 44.4 178 43.8 205.8 48 M122 27.4 C122.4 70 121.6 114 122 156" stroke="#1C1B18" strokeWidth={1.25} />
        <path d="M122 27.4 C102 19.4 66 18.8 38.6 23.4 C38 67 39 110 38.4 152.4 C66 148.2 102 148.6 122 156 C142 148.6 178 148.2 205.8 152.2 C205.2 110 206.4 67 205.8 23.2 C178 18.8 142 19.4 122 27.4 Z" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M45 81.6 C66 78.6 96 79 115 84.4 M45 114.4 C66 111.4 96 111.8 115 117.2 M150 80.8 C168 78.4 184 78.6 199 80.8 M150 113.6 C168 111.2 184 111.4 199 113.6" stroke="#DCD6CA" strokeWidth={1.5} />

        {/* What there is to count */}
        <path d="M50 35.6 C62 33.8 76 33.8 90 35.6" stroke="#1F5C43" strokeWidth={2.25} />
        <g stroke="#1C1B18" strokeWidth={1.5}>
          <path d="M55.6 57.4 C55.8 60 55.2 61.4 54.2 62.8 C53 64.4 52.6 65.4 52.6 67.2 L52.7 75.4 L62.3 75.3 L62.4 67.2 C62.4 65.4 62 64.4 60.8 62.8 C59.8 61.4 59.3 60 59.4 57.4 Z" fill="#1F5C43" />
          <path d="M51 91.4 C55.4 91 59.8 91.8 64 91.4 L64.1 107 C59.8 107.4 55.4 106.6 50.9 107 Z" fill="#FFFFFF" />
          <path d="M51 95.6 C55.4 95.2 59.8 96 64 95.6 L64.1 102.8 C59.8 103.2 55.4 102.4 50.9 102.8 Z" fill="#F2B632" />
          <path d="M51.6 139.4 C50.8 134.4 51 130 52.2 126.4 C51.4 125 51.4 123.8 51.8 122.4 C55.6 123.2 59.6 123.2 63.4 122.3 C63.8 123.8 63.8 125 62.9 126.4 C64.2 130 64.4 134.4 63.6 139.2 C59.6 138.8 55.6 138.9 51.6 139.4 Z" fill="#E6EFE9" />
        </g>
        <path d="M73 65.4 C84 65 96 66.2 107 68.6 M73 72.4 C80 72.3 87 72.8 94 73.8 M73 97 C84 96.8 94 97.8 103 99.8 M73 104 C79 104 85 104.4 91 105.2 M73 129.4 C84 129.2 96 130.4 107 132.8 M73 136.4 C78 136.4 83 136.8 88 137.4" stroke="#8A8377" strokeWidth={1.5} />

        {/* Where the counts go */}
        <text className="kx-ill-word" style={{ ...order(0), fontSize: 20 }} x="173" y="41" textAnchor="middle">
          Conteo
        </text>
        <path d="M157 102.4 C169 100.8 181 100.8 193 102.2 M157 135.2 C169 133.6 181 133.6 193 135" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
      </g>
      <g className="iv-count">
        <path d="M155 56.4 C168.6 54.8 182.4 54.7 196 55.8 L196 73.4 C182.4 72.3 168.6 72.4 155 74 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M163 68.6 C171.6 67.8 180 67.7 188.4 68.2" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
      </g>

      {/* Pita down the margin and its first knot */}
      <path className="iv-cord" pathLength={1} d="M138.6 22.2 C140.4 48 137 76 138.8 102 C139.6 118 137.6 130 138.8 142.6" stroke="#1F5C43" strokeWidth={2.25} />
      <path className="iv-fray" d="M138.8 142.6 C138 144.6 136.8 146 135.4 147.2 M138.8 142.6 C139.6 144.4 140.8 145.8 142.4 146.6" stroke="#1F5C43" strokeWidth={1.5} />
      <g className="iv-knot">
        <g transform="translate(138.8 65) scale(1.35)">
          <Knot />
        </g>
      </g>

      {/* Pencil resting on the notebook */}
      <g transform="translate(233 158.8) rotate(-10.5)">
        <g className="iv-lean">
          <Pencil length={92} />
        </g>
      </g>
    </svg>
  )
}
