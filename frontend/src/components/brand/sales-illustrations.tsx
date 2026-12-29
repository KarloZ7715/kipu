import type { CSSProperties } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

const order = (i: number) => ({ '--i': i }) as CSSProperties

/**
 * No sales yet: the receipt printer has fresh paper out and nothing printed on it, and the
 * spike beside it keeps the place of the first receipt.
 */
export function EmptySalesIllustration({ className }: { className?: string }) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className ? `kx-ill ${className}` : 'kx-ill'}>
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Receipt printer */}
      <g className="kx-ill-put" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
        {/* Back of the lid */}
        <path d="M44.4 97 C44.2 92 44.6 88.4 46.6 85.4 C48 83.2 50 82.4 52.8 82.4 C82 81.7 112 83.1 141.4 82.4 C144.2 82.4 146.2 83.3 147.6 85.4 C149.6 88.4 150 92 149.8 97 Z" fill="#1F5C43" />

        {/* Blank paper; the body hides the part still inside */}
        <g className="vt-paper">
          <path d="M63.6 28 C63.9 50 63.1 74 63.5 98 L130.7 98 C131 74 130.2 50 130.6 28 Z" fill="#FFFFFF" />
          <path d="M84 52 C91.6 51.5 102.4 52.5 110 52 M73.6 62 C79.6 61.5 85.6 62.5 91.6 62 M109 62 C112.8 61.6 116.8 62.4 120.6 62 M73.6 70.4 C78.2 70 83 70.8 87.6 70.4 M109 70.4 C112.8 70 116.8 70.8 120.6 70.4" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
          <path d="M73.6 80 C80 79.5 86 80.4 92 80 M109 80 C113 79.6 117 80.4 121 80" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
          {/* Its torn end, curled to the front */}
          <path className="vt-curl" d="M63.6 27 C63.4 18.6 67.6 14.6 74.4 14.6 C89.6 14.1 105 15.2 120 14.6 C127 14.6 130.8 18.8 130.6 27 C130.8 31 130.4 35 130.6 39.4 L126.4 35.6 L122.2 39.8 L118 35.8 L113.8 39.6 L109.6 35.6 L105.4 39.8 L101.2 35.8 L97 39.6 L92.8 35.6 L88.6 39.8 L84.4 35.8 L80.2 39.6 L76 35.6 L71.8 39.8 L67.6 35.8 L63.5 39.4 C63.8 35 63.4 31 63.6 27 Z" fill="#F8F5EF" />
        </g>

        {/* Tear bar */}
        <path d="M57 97.6 L57 91.4 L61 87.6 L65 91.6 L69 87.6 L73 91.4 L77 87.6 L81 91.6 L85 87.6 L89 91.4 L93 87.6 L97 91.6 L101 87.6 L105 91.4 L109 87.6 L113 91.6 L117 87.6 L121 91.4 L125 87.6 L129 91.6 L133 87.6 L137 91.4 L137.1 97.6 Z" fill="#F2B632" strokeWidth={1.5} />

        {/* Body */}
        <path d="M43.4 95.8 C79 95 115 96.7 150.8 95.8 C154.4 95.9 156.4 97.6 156.8 101 C158.8 118 160 137 160.8 154.4 C160.9 157.8 159.4 159.5 156 159.5 C117 160.3 77 158.9 38.2 159.7 C34.8 159.7 33.3 158 33.4 154.6 C34.2 137 35.4 118 37.4 101 C37.8 97.6 39.8 95.9 43.4 95.8 Z" fill="#F8F5EF" />
        <path d="M33.9 143.6 C75 142.8 118 144.5 160.3 143.6 C160.6 147.2 160.7 150.8 160.8 154.4 C160.9 157.8 159.4 159.5 156 159.5 C117 160.3 77 158.9 38.2 159.7 C34.8 159.7 33.3 158 33.4 154.6 C33.5 151 33.7 147.2 33.9 143.6 Z" fill="#1F5C43" />
        <path d="M50.4 113.6 C61 113 72 114.2 82.6 113.6 C83 119 82.5 124.6 82.8 130 C72 130.5 61 129.4 49.6 130 C49.8 124.6 50.2 119 50.4 113.6 Z" fill="#FFFFFF" strokeWidth={1.5} />
        <path d="M57.6 121.8 C63.4 121.3 69.6 122.2 75.4 121.8" stroke="#1F5C43" strokeWidth={2.25} />
        <path d="M106.4 119.8 L106.5 123.8" strokeWidth={2.5} />
        <g className="vt-key">
          <path d="M121.6 113.9 C126.6 113.5 132 114.3 137 113.9 C139 113.9 140 114.9 140.1 116.9 C140.5 120.1 140.3 123.5 140.6 126.7 C140.6 128.7 139.6 129.7 137.6 129.7 C132.2 130.1 126.6 129.3 121.2 129.7 C119.2 129.7 118.2 128.7 118.3 126.7 C118.3 123.5 118.6 120.1 118.7 116.9 C118.7 114.9 119.6 113.9 121.6 113.9 Z" fill="#F2B632" strokeWidth={1.5} />
          <path d="M125.6 123.3 C127 122.3 128.3 121.1 129.4 119.7 C130.6 121.2 131.8 122.3 133.2 123.2" strokeWidth={2} />
        </g>
        <path d="M44 152 C47.4 152.1 50.6 152.3 54 152 M140 152 C143.4 151.7 146.6 152.3 150 152" stroke="#E6EFE9" strokeWidth={2} />
      </g>

      {/* Receipt spike with the place of the first receipt */}
      <g className="kx-ill-put" style={order(2)} stroke="#1C1B18">
        <path d="M214 148 C214.3 108 213.7 67 214 26.4" strokeWidth={2.25} />
        <path d="M187.6 149 C188 147.4 189.4 146.7 191.4 146.7 C206.6 146.1 221.8 147.2 237 146.6 C239 146.6 240.4 147.4 240.8 149 C241.9 152.4 242.6 156 243 159.7 C223.6 160.3 204.4 159.2 185 159.8 C185.4 156 186.4 152.4 187.6 149 Z" fill="#1F5C43" strokeWidth={1.75} />
      </g>
      <g className="vt-place">
        <path d="M191.4 41.4 C206.4 40.8 221.8 42 236.8 41.3 C237.3 56 236.5 71 236.9 86 L232.4 82.4 L227.8 86.2 L223.2 82.4 L218.6 86.2 L214 82.4 L209.4 86.2 L204.8 82.4 L200.2 86.2 L195.6 82.4 L191.2 86 C190.8 71 191.8 56 191.4 41.4 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M199.6 63.4 C209 62.9 219 63.9 228.4 63.4" stroke="#DCD6CA" strokeWidth={2} />
        <path d="M199.6 72.4 C205 72 210.6 72.8 216 72.4" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
      </g>
      <path className="kx-ill-put" style={order(2)} d="M214 52 C214.2 44 213.8 35 214 26.4" stroke="#1C1B18" strokeWidth={2.25} />

      {/* Its tag, tied with pita */}
      <g className="pc-swing vt-tag">
        <path d="M212.6 100 C209.4 104.6 209.6 109 213.4 114.4 M215.4 100 C218.6 104.6 218.4 109 214.6 114.4" stroke="#1F5C43" strokeWidth={2} />
        <path d="M193.6 110.6 C206.6 110 221.4 111.2 234.4 110.6 C238 113.6 241.2 116.6 244 120 C244.4 125.6 243.8 131 244.1 136.4 C244.1 138.4 243 139.4 241 139.4 C223 140 205 138.8 187 139.5 C185 139.5 183.9 138.4 183.9 136.4 C183.5 131 184.3 125.6 184 120 C186.8 116.6 190 113.6 193.6 110.6 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M214 115.6 L214.1 115.7" stroke="#1C1B18" strokeWidth={3} />
        <text className="kx-ill-word" style={{ ...order(0), fontSize: 20 }} x="214" y="133.6" textAnchor="middle">
          Ventas
        </text>
      </g>
      <g className="vt-knot">
        <g transform="translate(214 99)">
          <Knot />
        </g>
      </g>
    </svg>
  )
}
