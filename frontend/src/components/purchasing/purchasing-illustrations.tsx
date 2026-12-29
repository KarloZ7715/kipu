import type { CSSProperties } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

const order = (i: number) => ({ '--i': i }) as CSSProperties

/** Goods arrived with their invoice; the clipboard still has an empty place for it. */
export function EmptyPurchasesIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="280" height="172" viewBox="0 0 320 196" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
<path d="M14 180 C110 178.9 212 181.1 306 179.8" stroke="#1C1B18" strokeWidth={1.75}/>
<g className="kx-ill-put" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
<path d="M46 112 C46.4 98 45.8 86 47.4 74 C46 71.4 45.8 69 46.6 66.4 C53.4 67.8 62 67.8 69 66.2 C70 69 69.4 71.6 68.2 74 C70 86 69.6 98 70 112 Z" fill="#F8F5EF"/>
<path d="M46.4 86 C54 85.3 62 86.7 69.6 85.9 L69.9 98.4 C62 99 54 97.9 46.2 98.5 Z" fill="#F2B632" strokeWidth={1.5}/>
<path d="M47.4 74 C54 75.6 61.6 75.5 68.2 74" stroke="#1F5C43" strokeWidth={2.25}/>
<path d="M79.4 61.6 C79.6 66 79.2 69 78.2 71.4 C76.4 74.6 73.8 76.8 73.8 81.4 C74 92 73.6 102 73.8 112 L94.2 112 C94.4 102 94 92 94.2 81.4 C94.2 76.8 91.6 74.6 89.8 71.4 C88.8 69 88.5 66 88.6 61.6 Z" fill="#E6EFE9"/>
<path d="M78.4 55.6 C82 55.2 86 56 89.8 55.5 L89.6 61.6 C86 62 82 61.3 78.6 61.7 Z" fill="#1F5C43"/>
</g>
<g className="kx-ill-put" style={order(1)}>
<path d="M101.4 60.6 C112.4 58.6 123.8 58 135.2 56.2 C137.6 75.6 139.2 95 141.6 114 L107 114 C105.4 96 103.6 78.4 101.4 60.6 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75}/>
<path d="M107.6 69 C113 68.2 118.6 67.8 124 66.8" stroke="#1F5C43" strokeWidth={2.25}/>
<path d="M108.6 77.4 C115.6 76.4 123 75.9 130.2 74.7 M109.5 85 C115 84.3 120.4 83.8 126 83 M110.4 92.6 C117.4 91.7 124.8 91.2 132 90" stroke="#8A8377" strokeWidth={1.5}/>
<path d="M122.8 100.4 C126.2 100 129.8 99.7 133.2 99.1" stroke="#F2B632" strokeWidth={2.5}/>
</g>
<g stroke="#1C1B18" strokeWidth={1.75}>
<path d="M36 108.4 C31 103.4 25.4 99 19.4 95.2 C16.8 99 14.6 103 12.8 107.2 C19.6 110.6 26.4 114 33.4 116.6 M148 108.2 C153.4 104.4 159 101.2 165 98.4 C167.2 102.4 169 106.6 170.4 111 C163.6 113.2 157 115.2 150.4 116.8" fill="#E6EFE9"/>
<path d="M36 108.4 C73 107.5 111 109.3 148 108.2 C148.6 132 147.8 156 148.3 179.6 C111 180.3 73 179 35.7 179.8 C35.2 156 36.4 132 36 108.4 Z" fill="#E6EFE9"/>
<path d="M82.6 108.2 C82.9 114.6 82.3 121 82.6 127.4 C89 127 95.4 127.8 101.8 127.3 C101.5 121 102 114.6 101.8 108.3" fill="#F8F5EF" strokeWidth={1.5}/>
<path d="M48 163.6 C54.6 163 61.4 164 68 163.4 M48.2 170 C52.4 169.7 56.6 170.2 60.8 169.8" stroke="#8A8377" strokeWidth={1.5}/>
<path d="M124.4 171.4 C124.6 166.4 124.2 161.6 124.4 156.8 M120.4 160.8 C121.9 159.6 123.3 158.2 124.4 156.4 C125.6 158.1 127 159.5 128.6 160.6 M134.6 171.4 C134.8 166.4 134.4 161.6 134.6 156.8 M130.8 160.8 C132.2 159.6 133.5 158.2 134.6 156.4 C135.8 158.1 137.2 159.5 138.8 160.6" strokeWidth={1.5}/>
</g>
<g className="pc-swing pc-clipboard">
<path d="M238 17 C232.4 22 228.4 26.8 226.4 33.6 M238 17 C243.4 22 247.6 26.8 249.6 33.6" stroke="#1F5C43" strokeWidth={2}/>
<path d="M194.6 36 C223 35.1 253 36.9 281.4 35.9 C284 35.9 285.2 37.2 285.2 39.8 C285.8 77 284.8 114 285.4 151 C285.4 153.8 284.2 155 281.6 155 C253 155.8 223 154.4 194.4 155.3 C191.8 155.3 190.6 154 190.6 151.4 C190 114 191.2 77 190.8 40 C190.8 37.3 192 36 194.6 36 Z" fill="#F2B632" stroke="#1C1B18" strokeWidth={1.75}/>
<path d="M198.6 47.4 C225 46.6 251 48.2 277.4 47.3 C278 80 277.2 113 277.6 146.6 C251 147.4 225 146 198.4 146.8 C198 113 199 80 198.6 47.4 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.5}/>
<g>
<path d="M207 62.6 C227.6 61.9 248.6 63.3 269.2 62.5 C269.7 86.6 268.9 111 269.3 135.4 C248.6 136.1 227.6 134.9 206.8 135.6 C206.4 111 207.3 86.6 207 62.6 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5"/>
<path className="pc-write" pathLength={1} d="M213.6 80.3 C213.1 84.4 212.7 88.5 212.3 92.2 M211.6 80.8 C214.4 80.1 217.7 79.9 220.6 79.8 M213.1 86 C215.2 85.5 217.3 85.3 219.3 85.2 M226.7 86.3 C224.2 84.9 221.3 86.8 221.3 89.6 C221.4 92.6 225 92.2 226.7 86.8 C226.4 89.3 226.5 91.6 228.7 91.7 M234.9 86.8 C232.9 85.2 230.1 87.1 230.1 89.6 C230.3 92.4 233.2 92.4 235.2 90.9 M239 81.4 C238.5 85.2 237.8 88.5 238.2 90.4 C238.4 92.1 239.8 92.1 241 91.2 M236.2 85.5 C238.2 85.2 240.1 85 242.1 84.9 M243.6 86 C243.1 89 242.8 91.9 245.1 91.9 C247.2 91.9 248.5 89 248.8 86 C248.7 88.8 248.5 91.4 250.1 91.7 M252.1 86 C252.1 88 251.9 89.9 251.8 91.7 M251.9 88.5 C252.8 86.7 254.1 85.8 255.7 86.2 M262.4 86.3 C260 84.9 257 86.8 257 89.6 C257.2 92.6 260.8 92.2 262.4 86.8 C262.1 89.3 262.3 91.6 264.4 91.7" stroke="#1F5C43" strokeWidth={2}/>
<path d="M219 108.4 C231.6 107.8 244.4 109 257 108.3 M219 118.4 C228 117.9 237 118.9 246 118.3" stroke="#DCD6CA" strokeWidth={2}/>
</g>
<path d="M223 32.8 C233 32.2 243 33.4 253 32.7 C255 32.7 255.8 33.6 255.9 35.4 L257.4 50 C257.5 52 256.7 52.9 254.8 52.9 C243.6 53.4 232.4 52.4 221.2 53 C219.3 53 218.5 52.1 218.6 50.2 L220.2 35.4 C220.3 33.7 221.1 32.8 223 32.8 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.75}/>
<path d="M225 46.4 C233.6 45.9 242.4 46.9 251 46.3" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
<path d="M238 13.6 C240.3 13.5 241.5 14.9 241.4 17 C241.5 19.3 240.2 20.4 238 20.4 C235.8 20.4 234.6 19.2 234.7 17 C234.6 14.9 235.8 13.6 238 13.6 Z" fill="#1C1B18"/>
<g stroke="#1C1B18" strokeWidth={1.5}>
<path d="M201 172.4 C218 171.9 236 173 253.6 172.4 L264.6 176 L253.6 179.4 C236 179.8 218 179 201 179.5 Z" fill="#F2B632"/>
<path d="M253.6 172.4 C255.4 174 252.6 175 254.4 176.4 C255.4 177.6 252.8 178.4 253.6 179.4 L264.6 176 Z" fill="#F8F5EF"/>
<path d="M260.8 174.8 L264.6 176 L260.8 177.2" fill="#1C1B18"/>
<path d="M207.6 172.3 L207.6 179.4 M212 176 C224.6 175.6 237 176.4 249.6 176" strokeWidth={1}/>
</g>
    </svg>
  )
}

/** The shop's contact book, open at A with its first line blank. */
export function EmptySuppliersIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="280" height="172" viewBox="0 0 320 196" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
<path d="M14 180 C110 178.9 212 181.1 306 179.8" stroke="#1C1B18" strokeWidth={1.75}/>
<g className="kx-ill-put" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
<path d="M34.4 141 C48 140.2 62 141.6 75.6 140.8 C77.8 140.8 79 141.7 79.6 143.8 C82.6 154.6 85.2 164 87.2 174.6 C87.8 178 86.6 179.7 83.2 179.7 C65 180.2 45.6 179.2 27 179.8 C23.6 179.8 22.3 178.1 22.9 174.8 C24.8 164 27.4 154.6 30.4 143.9 C31 141.8 32.2 141 34.4 141 Z" fill="#1F5C43"/>
<path d="M41 151.4 C50 150.8 60 152 69 151.3 C70.6 158 71.8 164.4 73 171 C61 171.6 49 170.6 37 171.2 C38.2 164.4 39.4 158 41 151.4 Z" fill="#F8F5EF" strokeWidth={1.5}/>
<path d="M47.2 156.6 L47.3 156.7 M55 156.6 L55.1 156.7 M62.8 156.6 L62.9 156.7 M46.2 161.4 L46.3 161.5 M55 161.4 L55.1 161.5 M63.8 161.4 L63.9 161.5 M45.2 166.4 L45.3 166.5 M55 166.4 L55.1 166.5 M64.8 166.4 L64.9 166.5" strokeWidth={2.5}/>
<path d="M44 140.6 L44 134.6 M66 140.6 L66 134.6" strokeWidth={2.25}/>
<path d="M22.6 124.6 C43.6 119.4 66.4 119.4 87.4 124.4 C91 125.4 92.4 127.4 92.3 130.6 C92.4 134.8 91 137.6 87.6 137.6 L77 137.7 C74.2 137.7 73.2 136 72.8 133.4 C61 131.6 49 131.6 37.2 133.4 C36.8 136 35.8 137.8 33 137.8 L22.4 137.8 C19 137.8 17.6 134.8 17.7 130.8 C17.6 127.6 19 125.6 22.6 124.6 Z" fill="#E6EFE9"/>
</g>
<g>
<g>
<g className="pc-tab" style={order(0)}>
<path d="M262 56 C268 55.6 274 56.3 279.4 56 C282.4 56 283.7 57.3 283.7 60 L283.8 70 C283.8 72.7 282.5 74 279.5 74 C274 74.3 268 73.7 262 74 Z" fill="#F2B632" stroke="#1C1B18" strokeWidth={1.5}/>
<path d="M271.4 69.8 C272.7 66.5 273.8 63.3 274.8 60.2 C275.7 63.3 276.7 66.5 277.8 69.8 M272.5 66.7 C274 66.4 275.6 66.5 276.9 66.4" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
<g className="pc-tab" style={order(1)}>
<path d="M262 76 C268 75.6 274 76.3 279.4 76 C282.4 76 283.7 77.3 283.7 80 L283.8 90 C283.8 92.7 282.5 94 279.5 94 C274 94.3 268 93.7 262 94 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.5}/>
<path d="M272.3 80.6 C272.5 83.7 272.2 86.7 272.3 89.6 C276.5 89.8 278 87.5 277.8 84.8 C277.7 82.2 275.7 80.2 272.3 80.6" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
<g className="pc-tab" style={order(2)}>
<path d="M262 96 C268 95.6 274 96.3 279.4 96 C282.4 96 283.7 97.3 283.7 100 L283.8 110 C283.8 112.7 282.5 114 279.5 114 C274 114.3 268 113.7 262 114 Z" fill="#F8F5EF" stroke="#1C1B18" strokeWidth={1.5}/>
<path d="M277.5 101.8 C275 99.3 271.4 101.4 271.4 105.2 C271.4 108.8 274.8 110.9 277.5 108.4 C277.6 107.5 277.5 106.5 277.5 105.6 C276.7 105.6 275.9 105.7 275 105.7" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
<g className="pc-tab" style={order(3)}>
<path d="M262 116 C268 115.6 274 116.3 279.4 116 C282.4 116 283.7 117.3 283.7 120 L283.8 130 C283.8 132.7 282.5 134 279.5 134 C274 134.3 268 133.7 262 134 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.5}/>
<path d="M272.7 120.4 C272.9 123.5 272.5 126.5 272.7 129.4 C274.4 129.2 275.9 129.5 277.5 129.3" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
<g className="pc-tab" style={order(4)}>
<path d="M262 136 C268 135.6 274 136.3 279.4 136 C282.4 136 283.7 137.3 283.7 140 L283.8 150 C283.8 152.7 282.5 154 279.5 154 C274 154.3 268 153.7 262 154 Z" fill="#F8F5EF" stroke="#1C1B18" strokeWidth={1.5}/>
<path d="M272.5 149.8 C272.7 146.7 272.3 143.7 272.5 140.6 C275.9 140.1 277.6 141.2 277.5 143.3 C277.4 145.4 275.4 146.1 272.7 145.9" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
<g className="pc-tab" style={order(5)}>
<path d="M262 156 C268 155.6 274 156.3 279.4 156 C282.4 156 283.7 157.3 283.7 160 L283.8 170 C283.8 172.7 282.5 174 279.5 174 C274 174.3 268 173.7 262 174 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.5}/>
<path d="M271.4 160.7 C273.5 160.4 275.7 160.8 277.8 160.5 M274.6 160.6 C274.8 163.7 274.4 166.7 274.6 169.8" stroke="#1C1B18" strokeWidth={1.5}/>
</g>
</g>
<path d="M110.6 48.4 C160 47.2 216 49.6 265.6 48.3 C266.4 92 265.4 135 266 179.4 C216 180.2 160 178.8 110.2 179.7 C109.6 136 111 92 110.6 48.4 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75}/>
<path d="M188 51.4 C168 43.4 138 42.8 116.6 47.4 C116 88 117 130 116.4 172.4 C138 168.2 168 168.6 188 176 C208 168.6 238 168.2 259.8 172.2 C259.2 130 260.4 88 259.8 47.2 C238 42.8 208 43.4 188 51.4 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75}/>
<path d="M116.6 47.4 C138 42.8 168 43.4 188 51.4 L188 75.8 C168 67.8 138 67.2 116.5 71.6 Z M188 51.4 C208 43.4 238 42.8 259.8 47.2 L259.8 71.4 C238 67.2 208 67.8 188 75.8 Z" fill="#E6EFE9"/>
<path d="M116.5 71.6 C138 67.2 168 67.8 188 75.8 C208 67.8 238 67.2 259.8 71.4 M188 51.4 C188.4 92 187.6 134 188 176" stroke="#1C1B18" strokeWidth={1.25}/>
<path d="M116.6 47.4 C138 42.8 168 43.4 188 51.4 C208 43.4 238 42.8 259.8 47.2" stroke="#1C1B18" strokeWidth={1.75}/>
<path d="M151 50.4 C153.2 50.4 154.4 51.8 154.3 53.8 C154.4 55.9 153.1 57.3 151 57.3 C148.9 57.3 147.6 55.9 147.7 53.8 C147.6 51.8 148.8 50.4 151 50.4 Z M145 65.4 C145.4 61.8 147.6 60.4 151 60.4 C154.4 60.5 156.7 62 157 65.8" stroke="#1F5C43" strokeWidth={2}/>
<path d="M219.6 52.2 C221 50.9 222.3 51 223.2 52.4 L224.6 54.8 C225.2 56 224.6 56.8 223.5 57.7 C224.4 59.9 225.9 61.4 228 62.4 C228.9 61.3 229.8 60.8 230.9 61.4 L233.2 63 C234.4 63.9 234.4 65.2 233 66.4 C229.4 69 218 60 219.6 52.2 Z" stroke="#1F5C43" strokeWidth={2}/>
<path d="M123 117 C142 113.8 163 114.4 180 119.6 M196 119.6 C213 114.4 234 113.8 253 116.8 M123 135 C142 131.8 163 132.4 180 137.6 M196 137.6 C213 132.4 234 131.8 253 134.8 M123 153 C142 149.8 163 150.4 180 155.6 M196 155.6 C213 150.4 234 149.8 253 152.8" stroke="#DCD6CA" strokeWidth={1.5}/>
<g>
<path d="M122.6 80.2 C141 77 163 77.6 180.2 82.8 L180.2 103 C163 97.8 141 97.2 122.5 100.4 Z M195.8 82.8 C213 77.6 235 77 253.6 80 L253.5 100.2 C235 97.2 213 97.8 195.8 103 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5"/>
</g>
</g>
<g className="pc-swing pc-bookmark">
<path d="M188 50.6 C189.8 82 186.2 113 188 143.8" stroke="#1F5C43" strokeWidth={2}/>
<g transform="translate(188 150)">
<Knot />
</g>
</g>
    </svg>
  )
}

const turn = (from: number, i: number) =>
  ({ '--a': `${from}deg`, '--i': i }) as CSSProperties

/**
 * No purchase matches the filters: the invoices on the wire hook are parted one by one, and
 * where the wanted one should hang there is only its place.
 */
export function NoMatchPurchasesIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* The place of the invoice that is not there */}
      <g className="st-ghost">
        <path d="M92 44 C105.4 43.4 118.6 44.6 132 43.9 C132.5 78 131.7 113 132.2 147 C118.6 147.7 105.4 146.5 91.8 147.2 C91.4 113 92.4 78 92 44 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M100 114 C105 113.6 110 114.4 115 114" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
        <path d="M100 124.4 C108 123.9 116 124.9 124 124.4 M100 134.4 C105.4 134 110.6 134.8 116 134.4" stroke="#DCD6CA" strokeWidth={2} />
      </g>

      {/* Invoices moved aside, back to front. Each one turns around the wire. */}
      <g transform="rotate(63 112 36)">
        <g className="st-part" style={turn(-63, 0)}>
          <path d="M95 27.4 C106.4 26.9 117.6 28 129 27.4 C129.5 55 128.7 83 129.2 110 C117.6 110.6 106.4 109.5 94.8 110.2 C94.4 83 95.4 55 95 27.4 Z" fill="#F2B632" stroke="#1C1B18" strokeWidth={1.75} />
          <path d="M101 66 C108.4 65.6 115.6 66.4 123 65.9 M101 76 C106 75.6 111 76.4 116 76 M101 86 C108.4 85.6 115.6 86.4 123 85.9 M112 99.4 C115.6 99 119.4 99.8 123 99.4" stroke="#1C1B18" strokeWidth={1.5} />
        </g>
      </g>
      <g transform="rotate(-64 112 36)">
        <g className="st-part" style={turn(64, 1)}>
          <path d="M96 27.4 C106.6 26.9 117.4 28 128 27.4 C128.5 57 127.8 87 128 116.4 L124 113 L120 116.6 L116 113 L112 116.8 L108 113 L104 116.6 L100 113 L96 116.4 C95.6 87 96.4 57 96 27.4 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.75} />
          <path d="M102 66 L110 65.9 M116 66 L122 65.9 M102 76 L107 75.9 M116 76 L122 75.9 M102 86 L109 85.9 M116 86 L122 85.9" stroke="#8A8377" strokeWidth={1.5} />
          <path d="M102 99 C108.6 98.5 115.4 99.4 122 98.9" stroke="#1F5C43" strokeWidth={2.25} />
        </g>
      </g>
      <g transform="rotate(37 112 36)">
        <g className="st-part" style={turn(-37, 2)}>
          <path d="M93.4 27.4 C105.8 26.8 118.2 28 130.6 27.3 C131.1 58 130.3 90 130.8 121 C118.2 121.7 105.8 120.5 93.2 121.2 C92.8 90 93.8 58 93.4 27.4 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
          <path d="M100 58 C105 57.6 110 58.4 115 58" stroke="#1F5C43" strokeWidth={2.25} />
          <path d="M100 69 C108 68.5 116 69.5 124 68.9 M100 79 C106 78.6 112 79.5 118 79 M100 89 C108 88.5 116 89.5 124 88.9" stroke="#8A8377" strokeWidth={1.5} />
          <path d="M111 108 C115.4 107.6 119.6 108.4 124 107.9" stroke="#F2B632" strokeWidth={2.5} />
        </g>
      </g>
      <g transform="rotate(-37 112 36)">
        <g className="st-part" style={turn(37, 3)}>
          <path d="M93.6 27.4 C105.8 26.8 118 28 130.2 27.3 C130.7 56 129.9 85 130.4 113 C118 113.7 105.8 112.5 93.4 113.2 C93 85 94 56 93.6 27.4 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
          <path d="M100 55.4 C106 54.9 112 55.9 118 55.4 L118.1 63.4 C112 63.9 106 63 99.9 63.5 Z" fill="#E6EFE9" stroke="#1C1B18" strokeWidth={1.25} />
          <path d="M100 74 C108 73.5 116 74.5 124 73.9 M100 84 C108 83.5 116 84.5 124 83.9" stroke="#8A8377" strokeWidth={1.5} />
          <path d="M100 100.6 C104.4 100.2 108.6 101 113 100.6" stroke="#1F5C43" strokeWidth={2.25} />
        </g>
      </g>

      {/* Wire hook on its nail */}
      <path d="M112 8.4 C112.3 17 111.7 27 112 36.4 C112.4 43 121.8 43.2 122.4 36.6 C122.6 33.4 122.2 30.8 122.4 27.8" stroke="#1C1B18" strokeWidth={2.25} />
      <path d="M112 5.6 C113.8 5.5 114.8 6.6 114.7 8.2 C114.8 10 113.7 10.9 112 10.9 C110.3 11 109.2 9.9 109.3 8.2 C109.2 6.6 110.3 5.6 112 5.6 Z" fill="#1C1B18" />

      {/* Desk calendar with the day that was asked for */}
      <g className="kx-ill-put" style={order(1)}>
        <path d="M206 108 C221 107.3 237 108.7 252 107.9 C252.6 125 251.8 142 252.3 159.6 C237 160.3 221 159.1 205.8 159.8 C205.4 142 206.4 125 206 108 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M206 108 C221 107.3 237 108.7 252 107.9 L252.1 120 C237 120.7 221 119.4 206 120.1 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75} />
        <path d="M217 111.6 C216.6 108.6 216.8 105.6 217.1 103 M241 111.6 C240.6 108.6 240.8 105.6 241.1 103" stroke="#1C1B18" strokeWidth={2.25} />
        <path d="M214 129 L217 128.9 M223 129 L226 128.9 M232 129 L235 128.9 M241 129 L244 128.9 M214 139.6 L217 139.5 M223 139.6 L226 139.5 M232 139.6 L235 139.5 M241 139.6 L244 139.5 M214 150.2 L217 150.1 M223 150.2 L226 150.1" stroke="#8A8377" strokeWidth={2.25} />
        <path className="st-ring" pathLength={1} d="M238.6 134.8 C233.8 132.6 227.4 134.6 227 139.4 C226.8 144.4 233 146.4 237 144.8 C241.2 143 241.6 136.6 235.4 133.8" stroke="#F2B632" strokeWidth={2.5} />
      </g>
    </svg>
  )
}

/**
 * No supplier matches the filters: the card index was flipped through, one card is already
 * out on the counter, and the contact asked for has a card without anybody on it.
 */
export function NoMatchSuppliersIllustration() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="kx-ill">
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* Back of the box and the card behind */}
      <path d="M40 101 C88 100 138 102 188 100.8 L191 159.6 L37 159.8 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75} />
      <g className="st-flip" style={order(3)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M46 74 C82 73.2 114 74.6 148 74 C149.4 70.6 150 67.4 151.6 64.4 C158 63.9 166 64.8 173 64.3 C175 67.4 175.4 70.6 177 73.8 L181.6 73.9 C182.2 100 181.4 122 181.8 141 L46 141.2 C45.6 122 46.4 99 46 74 Z" fill="#FFFFFF" />
      </g>

      {/* The card that has nobody on it */}
      <g className="st-rise">
        <path d="M66 22.4 C95 21.5 124 23.4 153 22.3 C153.5 54 152.7 86 153.1 118 L66 118.2 C65.6 86 66.4 54 66 22.4 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M89 34.4 C93.6 34.2 96.2 37.4 96.1 41.6 C96.2 46 93.4 49 89 49 C84.6 49.1 81.8 46 81.9 41.6 C81.8 37.4 84.4 34.3 89 34.4 Z M75.4 68.6 C75.6 59.6 80.4 55.6 89 55.6 C97.6 55.6 102.4 59.6 102.6 68.6" stroke="#1F5C43" strokeWidth={2} strokeDasharray="3 4" />
        <path d="M113 40 C122 39.4 132 40.7 141.6 40 M113 51 C119.6 50.6 126.4 51.5 133 51 M113 62 C122 61.4 132 62.7 141.6 62" stroke="#DCD6CA" strokeWidth={2} />
      </g>

      {/* Cards in front, still being thumbed */}
      <g className="st-flip" style={order(2)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M44 88 L48 87.9 C49.6 84.8 50 81.6 51.8 78.6 C58.6 78.1 65.6 79 72.6 78.5 C74.6 81.6 75 84.8 76.6 87.9 C112 88.7 148 87.2 184 88 C184.5 109 183.8 124 184.1 141 L44 141.2 C43.6 124 44.4 108 44 88 Z" fill="#E6EFE9" />
      </g>
      <g className="st-flip" style={order(1)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M42 98 C58 97.4 74 98.6 90 98 C91.6 94.8 92 91.6 93.8 88.6 C100.6 88.1 107.6 89 114.6 88.5 C116.6 91.6 117 94.8 118.6 97.9 C141 98.6 164 97.3 186 98 C186.5 116 185.8 127 186.1 141 L42 141.2 C41.6 127 42.4 115 42 98 Z" fill="#F2B632" />
      </g>
      <g className="st-flip" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M40 107.6 C72 106.9 104 108.2 136 107.6 C137.6 104.4 138 101.2 139.8 98.2 C146.6 97.7 153.6 98.6 160.6 98.1 C162.6 101.2 163 104.4 164.6 107.5 L188 107.6 C188.5 122 187.8 130 188.1 141 L40 141.2 C39.6 130 40.4 122 40 107.6 Z" fill="#FFFFFF" />
      </g>

      {/* Front of the box */}
      <path d="M34 117 C86 116 140 118.2 194 116.9 C194.5 131 193.7 145 194.2 159.6 C140 160.5 86 158.9 33.8 159.8 C33.4 145 34.4 131 34 117 Z" fill="#1F5C43" stroke="#1C1B18" strokeWidth={1.75} />
      <path d="M68 126.4 C98 125.6 130 127.2 160 126.3 C160.5 134 159.8 142 160.1 149.6 C130 150.4 98 149 67.9 149.8 C67.5 142 68.3 134 68 126.4 Z" fill="#F8F5EF" stroke="#1C1B18" strokeWidth={1.5} />
      <text className="kx-ill-word" style={{ ...order(0), fontSize: 18 }} x="113" y="143" textAnchor="middle">
        Proveedores
      </text>

      {/* A card already checked, left leaning on the box */}
      <g transform="rotate(-11 209 159)">
        <g className="kx-ill-put" style={order(2)}>
          <path d="M209 99.4 C222 98.7 235 100.1 248 99.3 C248.5 119 247.7 139 248.2 158.8 C235 159.5 222 158.3 208.8 159 C208.4 139 209.4 119 209 99.4 Z" fill="#FFFFFF" stroke="#1C1B18" strokeWidth={1.75} />
          <path d="M228.6 106 C231.8 105.9 233.6 108 233.5 111 C233.6 114.2 231.7 116.2 228.6 116.2 C225.5 116.3 223.6 114.2 223.7 111 C223.6 108 225.4 106 228.6 106 Z M218.8 130 C219 123.8 222.4 120.8 228.6 120.8 C234.8 120.8 238.2 123.8 238.4 130" fill="#E6EFE9" stroke="#1F5C43" strokeWidth={2} />
          <path d="M216 139 C224 138.5 233 139.5 241 139 M216 147.4 C221.6 147 227 147.9 232.6 147.4" stroke="#8A8377" strokeWidth={1.5} />
        </g>
      </g>
    </svg>
  )
}
