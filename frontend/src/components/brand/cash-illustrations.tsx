import type { CSSProperties } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

const order = (i: number) => ({ '--i': i }) as CSSProperties

const KEYS = [80.6, 92.8, 105].flatMap((y) =>
  [55.6, 71, 86.4].map((x) => ({ x, y })),
)

/** One loop of flex: an ink edge with the pita green inside, so crossings stay readable. */
function Flex({ d }: { d: string }) {
  return (
    <>
      <path d={d} stroke="#1C1B18" strokeWidth={5.5} />
      <path d={d} stroke="#1F5C43" strokeWidth={2.5} />
    </>
  )
}

/**
 * No shifts yet: the register is on the counter with its drawer closed and a blank strip ready,
 * and the shift notebook beside it is still tied.
 */
export function EmptyShiftsIllustration({ className }: { className?: string }) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className ? `kx-ill ${className}` : 'kx-ill'}>
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Register */}
      <g className="kx-ill-put" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
        {/* Blank strip; the body hides the part still inside */}
        <g className="cj-strip">
          <path d="M55 27.4 C56.8 24.6 58.8 24.4 60.6 27 C62.4 24.4 64.4 24.6 66.2 27.2 C68 24.5 70 24.5 71.8 27 C73.6 24.4 75.6 24.6 77.4 27.2 C79.2 24.5 81.2 24.7 83 27.2 C83.4 43 82.7 59 83 75 L55 75.2 C54.6 59 55.4 43 55 27.4 Z" fill="#FFFFFF" />
          <path d="M61 39.6 C66.4 39.1 71.6 40.1 77 39.6 M61 48.6 C64.6 48.2 68.2 49 71.8 48.6" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        </g>

        {/* Display on its pole */}
        <path d="M117.4 54 C117.7 60 117.2 66 117.5 73 L125.6 73 C125.3 66 125.9 60 125.6 54 Z" fill="#E6EFE9" />
        <path d="M95.6 29.6 C112.6 28.9 130 30.4 147 29.6 C149 29.7 150 30.7 150 32.7 C150.3 39 149.7 46 150 52.4 C150 54.4 149 55.4 147 55.4 C130 56 112.6 54.8 95.6 55.5 C93.6 55.5 92.6 54.4 92.6 52.4 C92.3 46 92.9 39 92.6 32.7 C92.6 30.7 93.6 29.7 95.6 29.6 Z" fill="#F8F5EF" />
        <path d="M99.4 36 C113.8 35.5 128.6 36.6 143.2 36 C143.5 40.4 143 44.8 143.3 49 C128.6 49.5 113.8 48.5 99.3 49.1 C99 44.8 99.7 40.4 99.4 36 Z" fill="#E6EFE9" strokeWidth={1.5} />
        <path d="M113.4 42.8 C119 42.3 125 43.2 130.6 42.6" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />

        {/* Body and keys */}
        <path d="M47.6 71.8 C80 71 112 72.7 144.4 71.8 C147.8 88 150.4 105 152.8 122.4 L39.2 122.4 C41.4 105 44.4 88 47.6 71.8 Z" fill="#1F5C43" />
        <path d="M50.4 65.2 C62.6 64.7 75.4 65.7 87.6 65.2 L87.7 72 C75.4 72.5 62.6 71.5 50.3 72.1 Z" fill="#F8F5EF" strokeWidth={1.5} />
        {KEYS.map(({ x, y }) => (
          <path key={`${x} ${y}`} transform={`translate(${x} ${y})`} d="M1.6 0 C4.6 -.3 7.6 .3 10.4 0 C11.5 0 12 .6 12 1.7 C12.2 3.6 11.8 5.4 12 7.2 C12 8.3 11.5 8.8 10.4 8.8 C7.6 9.1 4.6 8.6 1.6 8.9 C.5 8.9 0 8.3 0 7.2 C-.2 5.4 .2 3.6 0 1.7 C0 .6 .5 0 1.6 0 Z" fill="#FFFFFF" strokeWidth={1.5} />
        ))}
        <path d="M109 84.8 C117.4 84.3 126 85.3 134.4 84.8" stroke="#E6EFE9" strokeWidth={2} />
        <g className="cj-key">
          <path d="M109.4 92.8 C118 92.3 127 93.3 135.6 92.8 C137 92.9 137.7 93.6 137.8 95 C138.4 100.4 138.4 106 138.8 111.4 C138.8 113 138 113.8 136.6 113.8 C127.4 114.3 118.2 113.4 109 113.9 C107.6 113.9 106.8 113.1 106.8 111.6 C107 106 106.8 100.4 107.2 95 C107.2 93.6 108 92.9 109.4 92.8 Z" fill="#F2B632" strokeWidth={1.5} />
          <path className="cj-mark" pathLength={1} d="M116.4 103.4 C120.6 102.8 125 103.8 129.2 103.2" strokeWidth={2} />
        </g>

        {/* Drawer, closed */}
        <path d="M32.6 121.8 C75 121 117 122.8 159.4 121.8 C161.4 121.9 162.4 122.9 162.4 125 C162.8 136.4 162 148 162.4 159.5 C119 160.3 73 158.8 29.6 159.8 C29.2 148 30 136.4 29.6 125 C29.6 122.9 30.6 121.9 32.6 121.8 Z" fill="#1F5C43" />
        <path d="M38 129 C77 128.3 115 129.8 154 129 C154.4 137 153.7 145 154.1 152.8 C115 153.5 77 152.1 37.9 152.9 C37.5 145 38.4 137 38 129 Z" fill="#F8F5EF" strokeWidth={1.5} />
        <path d="M82 137.4 C91.4 136.9 100.8 137.9 110.2 137.4 C110.4 142 107.6 144.6 103.4 144.6 C98.6 144.9 93.6 144.4 88.8 144.7 C84.6 144.6 81.8 142 82 137.4 Z" fill="#F2B632" strokeWidth={1.5} />
        <path d="M141.6 139.4 L141.7 142.6" strokeWidth={2.5} />
      </g>

      {/* Shift notebook, tied */}
      <g className="kx-ill-put" style={order(2)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M188 95.4 C207 94.7 227 96.2 246 95.4 C248 95.5 249 96.5 249 98.6 C249.4 118 248.6 137 249 156.6 C249 158.8 248 159.7 246 159.7 L188 159.8 Z" fill="#FFFFFF" />
        <path d="M245.8 101 C246.2 119 245.5 137 245.8 154.6" stroke="#DCD6CA" strokeWidth={1.5} />
        <path d="M183 91.4 C202 90.6 220 92.2 239 91.3 C241.2 91.4 242.2 92.5 242.2 94.6 C242.6 115 241.8 136 242.2 156.4 C242.2 158.6 241.2 159.6 239 159.6 C220 160.3 202 158.9 183 159.8 C180.8 159.8 179.8 158.7 179.8 156.6 C179.4 136 180.2 115 179.8 94.6 C179.8 92.5 180.8 91.4 183 91.4 Z" fill="#E6EFE9" />
        <path d="M183 91.4 L190 91.2 C190.5 114 189.6 137 190 159.6 L183 159.8 C180.8 159.8 179.8 158.7 179.8 156.6 C179.4 136 180.2 115 179.8 94.6 C179.8 92.5 180.8 91.4 183 91.4 Z" fill="#1F5C43" />
        <path d="M194.8 100.6 C209 100 223.4 101.3 237.6 100.6 C238 107.4 237.3 114.2 237.6 121 C223.4 121.6 209 120.4 194.7 121.1 C194.3 114.2 195.2 107.4 194.8 100.6 Z" fill="#FFFFFF" strokeWidth={1.5} />
        <text className="kx-ill-word" style={{ ...order(1), fontSize: 15.5 }} x="215.6" y="115.4" stroke="none" textAnchor="middle">
          Turnos
        </text>
        <path d="M190 137.4 C207 138.4 225 136.6 242.1 137.5 M190 142 C207 143 225 141.2 242.1 142.1" stroke="#1F5C43" strokeWidth={2} />
        <path d="M180 137.2 C183.4 137.4 186.6 137.5 189.4 137.4 M180 141.8 C183.4 142 186.6 142.1 189.4 142" stroke="#E6EFE9" strokeWidth={2} />
      </g>
      <g className="cj-knot">
        <g transform="translate(216 139.6) scale(1.2)">
          <Knot />
        </g>
      </g>
    </svg>
  )
}

/**
 * No register here (none active, or a shift that does not exist): its place on the counter is
 * kept, with the tag on the wall and the flex coiled until somebody plugs it in.
 */
export function NoRegisterIllustration({ className }: { className?: string }) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className ? `kx-ill ${className}` : 'kx-ill'}>
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* The place of the register that is not there */}
      <g className="cj-place">
        <path d="M95.6 23.6 C112.6 22.9 130 24.4 147 23.6 C149 23.7 150 24.7 150 26.7 C150.3 33 149.7 40 150 46.4 C150 48.4 149 49.4 147 49.4 L125.6 49.5 C125.9 55 125.3 60 125.6 65.8 L144.4 65.8 C147.6 82 150.2 99 152.6 115.8 L159.4 115.8 C161.4 115.9 162.4 116.9 162.4 119 C162.8 130.4 162 142 162.4 153.5 L29.6 153.6 C29.2 142 30 130.4 29.6 119 C29.6 116.9 30.6 115.9 32.6 115.8 L39.4 115.9 C41.6 99 44.4 82 47.6 65.8 L117.4 65.9 C117.1 60 117.7 55 117.4 49.5 L95.6 49.5 C93.6 49.5 92.6 48.4 92.6 46.4 C92.3 40 92.9 33 92.6 26.7 C92.6 24.7 93.6 23.7 95.6 23.6 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M113.4 36.8 C119 36.3 125 37.2 130.6 36.6" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
        <path d="M45 115.9 C79 115.2 113 116.6 147 115.9 M57 79.6 L66.4 79.4 M72.4 79.4 L81.8 79.6 M87.8 79.5 L97.2 79.4 M56.4 91 L65.8 90.8 M72.2 90.8 L81.6 91 M88 90.9 L97.4 90.8 M55.8 102.4 L65.2 102.2 M72 102.2 L81.4 102.4 M88.2 102.3 L97.6 102.2 M110 91 C118 90.5 127 91.5 135 91 M110 102.4 C118.4 101.9 128 102.9 136.4 102.4 M84 134.6 C92 134.1 100 135.1 108 134.6" stroke="#DCD6CA" strokeWidth={2} />
      </g>

      {/* Counter mat */}
      <path d="M22.6 153.8 C71 153 121 154.7 169.4 153.7 C171.4 155.6 171.6 157.8 171 159.9 C121 160.6 71 159.2 21 159.7 C20.4 157.6 20.8 155.6 22.6 153.8 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Flex, coiled, and its plug */}
      <g className="kx-ill-put" style={order(2)}>
        <Flex d="M202 144.4 C213.4 144.2 221.6 147 221.6 150.6 C221.6 154.4 213.4 157.2 202 157.2 C190.6 157.3 182.6 154.4 182.6 150.8 C182.6 147 190.6 144.4 202 144.4 Z" />
        <Flex d="M203 139.4 C214.2 139.2 222.4 142 222.4 145.6 C222.4 149.4 214.2 152.2 203 152.2 C191.6 152.3 183.6 149.4 183.6 145.8 C183.6 142 191.6 139.4 203 139.4 Z" />
        <Flex d="M233 152.6 C226 152.8 226.8 143 219.6 137.8 C214 134.2 206 134 200 134.6 C189.8 135.4 182.4 137.6 182.6 141.2 C182.8 145 191 147.4 202 147.2 C209 147.2 215.4 146 218.6 144" />
        <path d="M245.4 149.6 L253.4 149.5 M245.4 155.4 L253.4 155.5" stroke="#1C1B18" strokeWidth={2.5} />
        <path d="M232.4 149.4 C235.4 149.2 236.6 146.2 239.6 146 C241.8 145.8 243.8 146.2 245.8 146 C246.2 150.4 245.6 154.8 246 159 C243.8 159.2 241.8 158.9 239.6 159 C236.6 158.9 235.4 156 232.4 155.8 C232 153.6 232.7 151.6 232.4 149.4 Z" fill="#F8F5EF" stroke="#1C1B18" strokeWidth={1.75} />
      </g>

      {/* Its tag */}
      <g className="pc-swing cj-tag">
        <path d="M214 34 C209.4 40 206.4 47 211.8 57 M214 34 C218.6 40 221.6 47 216.2 57" stroke="#1F5C43" strokeWidth={2} />
        <path d="M187.4 60.4 C194 59.9 199.6 60.6 204.4 55 C208.6 50.4 219.4 50.4 223.6 55 C228.4 60.6 234 60 240.6 60.4 C242.8 60.5 243.8 61.5 243.8 63.6 C244.2 73.8 243.5 84 243.8 94.4 C243.8 96.5 242.8 97.5 240.6 97.5 C223 98.2 205 96.9 187.4 97.6 C185.2 97.6 184.2 96.5 184.2 94.4 C183.8 84 184.5 73.8 184.2 63.6 C184.2 61.5 185.2 60.5 187.4 60.4 Z" fill="#F2B632" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M214 54.4 C215.7 54.3 216.7 55.3 216.6 56.9 C216.7 58.5 215.6 59.4 214 59.4 C212.4 59.5 211.3 58.4 211.4 56.9 C211.3 55.3 212.4 54.4 214 54.4 Z" fill="#F8F5EF" stroke="#1C1B18" strokeWidth={1.25} />
        <path d="M190.4 65.8 C206 65.2 222 66.5 237.6 65.8 C238 74.4 237.3 83 237.6 91.4 C222 92 206 90.8 190.3 91.5 C189.9 83 190.7 74.4 190.4 65.8 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.25} />
        <text className="kx-ill-word" style={{ ...order(0), fontSize: 24 }} x="213.2" y="85" textAnchor="middle">
          Caja
        </text>
      </g>
      <path d="M214 30.6 C215.8 30.5 216.8 31.6 216.7 33.2 C216.8 35 215.7 35.9 214 35.9 C212.3 36 211.2 34.9 211.3 33.2 C211.2 31.6 212.3 30.6 214 30.6 Z" fill="#1C1B18" />
    </svg>
  )
}
