import type { CSSProperties } from 'react'
import { Knot } from '@/components/brand/kipu-svgs'

const order = (i: number) => ({ '--i': i }) as CSSProperties

/**
 * No authorized devices yet: the counter PC is on and its pita is already knotted, but the stand
 * it leads to is empty, with only the place of the first device.
 */
export function EmptyDevicesIllustration({ className }: { className?: string }) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="272" height="172" viewBox="0 0 272 172" fill="none" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className ? `kx-ill ${className}` : 'kx-ill'}>
      <path d="M14 160 C92 158.9 180 161.1 258 159.8" stroke="#1C1B18" strokeWidth={1.75} />

      {/* The place of the device that is not there */}
      <g className="eq-place">
        <path d="M197.4 59.6 C211 59 225.4 60.2 239 59.6 C242.2 59.7 243.8 61.3 243.8 64.4 C244.2 91 243.5 118 243.8 145 L192.6 145 C192.2 118 193 91 192.6 64.4 C192.6 61.3 194.2 59.7 197.4 59.6 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M200.4 69 C212 68.5 224.4 69.5 236 69 C236.3 90 235.7 111 236 132 C224.4 132.5 212 131.5 200.4 132 C200 111 200.8 90 200.4 69 Z" stroke="#DCD6CA" strokeWidth={2} />
        <path d="M209 86.4 C215 85.9 221.4 86.9 227.4 86.4" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
        <path d="M209 97 C215 96.5 221.4 97.5 227.4 97 M209 106.4 C212.6 106 216.4 106.8 220 106.4" stroke="#DCD6CA" strokeWidth={2} />
      </g>

      {/* Pita from the PC to the stand; both hide its ends */}
      <path className="eq-cord" pathLength={1} d="M150 77 C164 75.4 172.6 82 173.6 95 C174.6 109 171.4 124 174.6 137 C176.8 146.4 184 151.6 194 152.4" stroke="#1F5C43" strokeWidth={2.5} />

      {/* Counter PC */}
      <g className="kx-ill-put" style={order(0)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M91.4 108 C91.8 118 90.6 128 88.4 137.4 L115.6 137.4 C113.4 128 112.2 118 112.6 108 Z" fill="#E6EFE9" />
        <path d="M74.6 136.6 C92.6 135.9 111.4 137.3 129.4 136.6 C132 136.7 133.4 138 133.8 140.4 L134.4 146 L69.6 146 L70.2 140.4 C70.6 138 72 136.7 74.6 136.6 Z" fill="#1F5C43" />
        <path d="M50.4 23.6 C84.6 22.8 119.4 24.5 153.6 23.6 C157 23.7 158.6 25.3 158.6 28.6 C159 53.6 158.2 79 158.6 104 C158.6 107.3 157 108.9 153.6 109 C119.4 109.7 84.6 108.2 50.4 109 C47 108.9 45.4 107.3 45.4 104 C45 79 45.8 53.6 45.4 28.6 C45.4 25.3 47 23.7 50.4 23.6 Z" fill="#1F5C43" />
        <path d="M53.4 31.6 C85.6 30.9 118.4 32.4 150.6 31.6 C151 51.6 150.3 71.6 150.6 91.6 C118.4 92.3 85.6 90.9 53.4 91.6 C53 71.6 53.8 51.6 53.4 31.6 Z" fill="#F8F5EF" strokeWidth={1.5} />
        <path d="M97.6 100.4 C100.6 100 103.4 100.8 106.4 100.4" stroke="#F2B632" strokeWidth={2.5} />

        {/* On screen, the place of a knot and of the name beside it */}
        <path d="M75 46.6 C81.4 46.3 83.2 52 83 60.6 C83.2 69.4 81.2 74.6 75 74.6 C68.8 74.8 66.8 69.2 67 60.6 C66.8 52 68.8 46.8 75 46.6 Z" fill="#FFF8E1" stroke="#8A8377" strokeWidth={1.5} strokeDasharray="2 3.5" />
        <path d="M95 55.6 C108 55 122 56.2 135 55.6" stroke="#1F5C43" strokeWidth={2.25} strokeDasharray="3 4.5" />
        <path d="M95 66.6 C103.6 66.1 112.4 67.1 121 66.6" stroke="#DCD6CA" strokeWidth={2} />

        {/* Keyboard */}
        <path d="M58.6 143.6 C87 142.9 117 144.3 145.4 143.6 C147.4 143.7 148.5 144.6 148.9 146.6 L151 156 C151.4 158.4 150.3 159.7 148 159.7 C117 160.3 87 159 56 159.7 C53.7 159.7 52.6 158.4 53 156 L55.1 146.6 C55.5 144.6 56.6 143.7 58.6 143.6 Z" fill="#F8F5EF" />
        <path d="M63 149 C81 148.6 99 149.5 117 149 M125 149 C130.4 148.7 135.6 149.3 141 149 M62 154.6 L69 154.6 M78 154.7 C93 154.3 109 155.1 124 154.6 M133 154.6 L142 154.6" stroke="#8A8377" strokeWidth={2} strokeDasharray="5 4.5" />
      </g>

      {/* Enamel cup of tinto */}
      <g className="kx-ill-put" style={order(1)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M21.4 143.6 C16.6 142.6 13.8 144.8 14 148.2 C14.2 151.8 17.6 153.8 22.4 152.6" />
        <path d="M20.6 138.6 C27.4 138.1 34.6 139.1 41.4 138.6 C41.8 144.6 41 150.4 39.8 155.4 C39 158.4 37.4 159.7 34.6 159.7 C32.2 159.9 29.8 159.6 27.4 159.7 C24.6 159.7 23 158.4 22.2 155.4 C21 150.4 20.2 144.6 20.6 138.6 Z" fill="#FFFFFF" />
        <path d="M20.6 139.4 C27.4 138.9 34.6 139.9 41.4 139.4" stroke="#2F4A7A" strokeWidth={2.5} />
      </g>

      {/* Empty stand */}
      <g className="kx-ill-put" style={order(2)} stroke="#1C1B18" strokeWidth={1.75}>
        <path d="M188.4 148.4 C207.6 147.7 228.8 149.1 248 148.4 C250 148.5 251.1 149.5 251.5 151.4 L253 159.7 C230 160.3 206.4 159.2 183.4 159.8 L184.9 151.4 C185.3 149.5 186.4 148.5 188.4 148.4 Z" fill="#1F5C43" />
        <path d="M187.4 141.4 C207.6 140.7 228.8 142.1 249 141.4 C250.4 141.5 251 142.2 251 143.6 C251.2 145.2 250.8 146.8 251 148.4 C229.4 149 207 147.9 185.4 148.5 C185.6 146.8 185.2 145.2 185.4 143.6 C185.4 142.2 186 141.5 187.4 141.4 Z" fill="#F8F5EF" />
      </g>

      <g className="eq-knot">
        <g transform="translate(173.6 112) scale(1.3)">
          <Knot />
        </g>
      </g>
    </svg>
  )
}
