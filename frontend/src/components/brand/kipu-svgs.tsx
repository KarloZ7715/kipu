import { computeFactorStepRatio } from '@/lib/money'

export function KipuLogo({
  size = 28,
  className,
}: {
  size?: number
  className?: string
}) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={size}
      height={size}
      viewBox="0 0 36 36"
      fill="none"
      stroke="currentColor"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className ?? 'text-monte dark:text-monte-tint'}
    >
      <path
        className="logo-stem"
        d="M10.6 4.2 C10 12.6 11.2 22.4 10.5 31.8"
        strokeWidth="5"
      />
      <path
        className="logo-arms"
        d="M27.6 4.8 C24.6 10.6 19.6 15.2 13 18 C19.4 20.4 24.4 25.2 28 31.6"
        strokeWidth="5"
      />
      <g className="logo-knot">
        <path
          d="M12.6 11.2 C17.2 11 18.6 14.2 18.4 18 C18.6 22.2 17 24.8 12.6 24.8 C8 25 6.6 22 6.8 18 C6.6 13.8 8.2 11.3 12.6 11.2 Z"
          fill="#F2B632"
          strokeWidth="2"
        />
        <path
          className="logo-wrap"
          pathLength={1}
          d="M7.2 18.2 C10.8 17.7 14.4 15.9 17.2 13.4"
          strokeWidth="1.75"
        />
        <path
          className="logo-wrap"
          pathLength={1}
          d="M8 22.8 C11.8 22 15.4 20.2 18.2 17.4"
          strokeWidth="1.75"
        />
      </g>
    </svg>
  )
}

export function Knot() {
  return (
    <g
      className="knot"
      stroke="#1F5C43"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path
        strokeWidth="1.75"
        d="M1.3 6 C2.1 8.4 3.1 10 4.7 11.2 M-1.4 6 C-2.2 8.6 -3.4 10.2 -5.4 11.2"
      />
      <path
        strokeWidth="1.75"
        fill="#F2B632"
        d="M0 -6.2 C3.6 -6.4 4.6 -3.6 4.4 0 C4.5 3.8 3.4 6.2 0 6.2 C-3.4 6.3 -4.5 3.6 -4.4 0 C-4.5 -3.8 -3.4 -6.1 0 -6.2 Z"
      />
      <path
        strokeWidth="1.5"
        d="M-4 0 C-1.2 -0.4 1.4 -2 3.6 -4.1 M-3.4 4.5 C-0.4 3.9 2.4 2.2 4.3 -0.1"
      />
    </g>
  )
}

// Starts and ends at the knot (168,19), clockwise: first ~46% is the bottom edge.
const NAV_CORD =
  'M168 19 C168.4 29 166 34.4 157 34.6 C110 33.6 62 35.4 15 34.4 C6.2 34.4 3 29.5 3.2 18.5 C3 8 6.5 3.6 15 3.6 C62 4.6 110 2.9 157 4 C166 4.2 168.6 9 168 19'

export function NavCord() {
  return (
    <svg
      aria-hidden="true"
      className="nav-cord"
      width="176"
      height="38"
      viewBox="0 0 176 38"
      fill="none"
    >
      <path className="nav-cord-fill" d={NAV_CORD} />
      <path className="nav-cord-line" pathLength={1} d={NAV_CORD} />
      <g transform="translate(168 19)">
        <Knot />
      </g>
    </svg>
  )
}

export function ShelfIcon({ active = false }: { active?: boolean }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="20"
      height="20"
      viewBox="0 0 20 20"
      fill="none"
      stroke={active ? '#1F5C43' : 'currentColor'}
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="shrink-0"
    >
      <path
        d="M3.6 11.8 C5.4 11.6 7.2 12 9 11.8"
        stroke="#F2B632"
        strokeWidth="2"
      />
      <path d="M3.5 16.4 C3.4 14.1 3.6 11.9 3.5 9.6 C3.4 8.2 3.8 7.2 4.6 6.3 C5.3 5.4 5.1 4.1 5.1 2.7 C5.9 2.6 6.8 2.6 7.5 2.7 C7.6 4.1 7.3 5.3 8 6.3 C8.9 7.3 9.2 8.2 9.1 9.6 C9 11.9 9.2 14.2 9.1 16.4" />
      <path d="M11.6 16.4 C11.7 14 11.5 11.6 11.6 9.3 C13.4 9.1 15.2 9.3 17 9.2 C17.1 11.6 16.9 14 17 16.4" />
      <path d="M14.3 9.3 L14.3 11.8" />
      <path d="M2 16.6 C7.3 16.2 12.7 16.9 18 16.5" />
      <path d="M4.4 16.7 L4.3 18.5 M15.6 16.7 L15.7 18.5" />
    </svg>
  )
}

export function PurchasesBoxIcon({ active = false }: { active?: boolean }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="20"
      height="20"
      viewBox="0 0 20 20"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="shrink-0"
    >
      <g stroke={active ? '#1F5C43' : 'currentColor'} strokeWidth="1.5">
        <path d="M10 2.2 L10 6.6 M8 4.9 C8.8 5.5 9.5 6.2 10 7 C10.6 6.2 11.2 5.5 12 4.9" />
        <path d="M3.4 8.9 C7.8 8.6 12.2 9.2 16.6 8.8 C16.8 11.7 16.5 14.6 16.7 17.4 C12.2 17.7 7.8 17.2 3.3 17.5 C3.2 14.6 3.6 11.8 3.4 8.9 Z" />
        <path d="M3.4 8.9 C2.8 7.7 2 6.7 1.2 5.9 M16.6 8.8 C17.2 7.7 18 6.7 18.8 5.8" />
      </g>
      <path d="M6.2 13.6 C7.6 13.4 9 13.8 10.4 13.5" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

export function SuppliersBookIcon({ active = false }: { active?: boolean }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="20"
      height="20"
      viewBox="0 0 20 20"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="shrink-0"
    >
      <g stroke={active ? '#1F5C43' : 'currentColor'} strokeWidth="1.5">
        <path d="M4.4 2.8 C7.6 2.5 10.8 3 14 2.7 C14.9 2.7 15.4 3.2 15.3 4.1 C15.1 8 15.5 12 15.3 15.9 C15.3 16.8 14.8 17.3 13.9 17.3 C10.8 17.5 7.6 17.1 4.5 17.4 C3.6 17.4 3.1 16.9 3.1 16 C3.3 12 2.9 8 3.1 4.1 C3.1 3.3 3.6 2.8 4.4 2.8 Z" />
        <path d="M9.2 6 C10.5 6 11.1 6.8 11.1 7.8 C11.1 8.9 10.4 9.7 9.2 9.7 C8 9.7 7.3 8.9 7.3 7.8 C7.3 6.8 8 6 9.2 6 Z M6 13.9 C6.2 12.2 7.4 11.6 9.2 11.6 C11 11.6 12.2 12.2 12.4 13.9" />
        <path d="M17.8 9.1 L17.8 10.9 M17.8 13.4 L17.8 15.2" />
      </g>
      <path d="M17.8 4.8 L17.8 6.6" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

export function DrawerCabinetIcon({ active = false }: { active?: boolean }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="20"
      height="20"
      viewBox="0 0 20 20"
      fill="none"
      stroke={active ? '#1F5C43' : 'currentColor'}
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="shrink-0"
    >
      <path d="M4 2.8 C8 2.5 12 3 16 2.7 C16.9 2.7 17.4 3.2 17.3 4.1 C17.1 8 17.5 12 17.3 15.9 C17.3 16.8 16.8 17.3 15.9 17.3 C12 17.5 8 17.1 4.1 17.4 C3.2 17.4 2.7 16.9 2.7 16 C2.9 12 2.5 8 2.7 4.1 C2.7 3.3 3.2 2.8 4 2.8 Z" />
      <path d="M2.8 10.1 C7.6 9.8 12.4 10.3 17.2 10" />
      <path d="M8 6 C8.6 6.9 11.4 6.9 12 6" />
      <path d="M8 13.3 C8.6 14.2 11.4 14.2 12 13.3" />
    </svg>
  )
}

export function TapeStrip({ className }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="56"
      height="16"
      viewBox="0 0 56 16"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path
        d="M3.4 2.2 C19.6 1.4 36.4 2.6 52.8 1.8 L51.2 4.6 L53.4 7.2 L51.4 9.8 L53.2 13.6 C36.4 14.4 19.6 13.2 3 14.2 L4.8 11 L2.6 8.4 L4.6 5.6 Z"
        fill="#E6EFE9"
        fillOpacity="0.92"
        stroke="#1F5C43"
        strokeOpacity="0.4"
        strokeWidth="1"
      />
      <path
        d="M12 5.6 C20 5 28 6 35 5.4 M24 10.6 C31 10 38 11 44 10.4"
        stroke="#1F5C43"
        strokeOpacity="0.18"
        strokeWidth="1"
      />
    </svg>
  )
}

export function EmptyCatalogIllustration({ className }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="280"
      height="130"
      viewBox="0 0 280 130"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path
        d="M12 20 C52 27 96 31 140 31 C184 31 228 26 268 18"
        stroke="#1F5C43"
        strokeWidth="3"
      />
      <g stroke="#1F5C43" strokeWidth="2">
        <path
          d="M12 14.5 C15.4 14.4 17 16.8 16.9 20 C17 23.4 15.2 25.5 12 25.5 C8.8 25.6 7 23.2 7.1 20 C7 16.6 8.8 14.5 12 14.5 Z"
          fill="#1F5C43"
        />
        <path
          d="M268 12.5 C271.4 12.4 273 14.8 272.9 18 C273 21.4 271.2 23.5 268 23.5 C264.8 23.6 263 21.2 263.1 18 C263 14.6 264.8 12.5 268 12.5 Z"
          fill="#1F5C43"
        />
        <path d="M49 25.6 C49.6 36 48.6 46 49 57" />
        <path d="M96 29.6 C95.4 38 96.6 47 96 56" />
        <path d="M140 31 C140.4 36 139.7 41 140 46" />
        <path d="M184 29.4 C184.6 38 183.6 47 184.6 58" />
        <path d="M231 24.5 C230.5 32 231.4 39 231 46" />
      </g>
      <g stroke="#1C1B18" strokeWidth="1.75">
        <path
          d="M49 57 C55 59.8 61.2 63 67 66.4 C67.3 73.6 66.7 81 67 88.4 C61.2 92 55 95.2 49 98.4 C42.8 95.3 36.8 92 31 88.4 C30.7 81 31.3 73.6 31 66.4 C36.8 62.9 42.9 59.8 49 57 Z"
          fill="#F8F5EF"
        />
        <path
          d="M49 57 C55 59.8 61.2 63 67 66.4 C61.2 69.9 55.1 73.1 49 76.2 C42.9 73.2 36.8 70 31 66.4 C36.8 62.9 42.9 59.8 49 57 Z"
          fill="#E6EFE9"
        />
        <path d="M49 76.2 C49.3 83.6 48.7 91 49 98.4" />
        <path
          d="M40 61.6 C46 64.6 52.2 67.8 58 71.4 L58 78.6"
          strokeWidth="1.5"
        />
        <path d="M88.6 74 C88 63 91 56.2 96 56 C101 56.2 104 63 103.4 74" />
        <path
          d="M81 72.4 C91 71.7 101 72.8 111 72.2 C111.6 84.4 112.6 96.6 113.4 109 C102 109.8 90 108.8 78.6 109.4 C79.6 97 80.4 84.6 81 72.4 Z"
          fill="#E6EFE9"
        />
        <path d="M88.4 98.6 C93.4 98 98.4 99 103.6 98.4" stroke="#1F5C43" />
        <path
          d="M184.6 51.6 C189.6 55.4 194.4 59.6 199 64 C199.8 75 199.4 86 200.4 96.6 C191 97.8 181.6 97.4 172.4 98.6 C171.6 87.4 171.2 76.4 170.4 65.2 C174.8 60.4 179.6 55.8 184.6 51.6 Z"
          fill="#F8F5EF"
        />
        <path
          d="M184.7 58 C186.8 58 187.8 59.4 187.7 61 C187.8 62.9 186.6 64 184.7 64 C182.8 64 181.7 62.8 181.8 61 C181.7 59.2 182.8 58 184.7 58 Z"
          fill="#FFFFFF"
          strokeWidth="1.5"
        />
        <path
          d="M177.6 76.6 C183 75.8 188 76.6 193.4 75.8 M178.2 84.4 C181.8 83.9 185 84.4 188.6 83.8"
          stroke="#8A8377"
        />
        <path
          d="M226 50 C225.8 53.6 226.4 57 225.8 60 C224.8 64.2 219.4 66.4 219.4 72.6 C219.8 82.4 219 92.2 219.6 102 C219.7 104.2 220.8 105.2 223 105.2 C228.4 105 233.8 105.5 239 105.2 C241.2 105.2 242.3 104.1 242.4 102 C242.9 92.2 242.2 82.4 242.6 72.6 C242.6 66.4 237.2 64.2 236.2 60 C235.6 57 236.2 53.6 236 50 Z"
          fill="#F8F5EF"
        />
        <path
          d="M219.5 77.4 C227 76.8 235 77.8 242.5 77.2 L242.5 93.4 C235 94 227 93 219.5 93.6 Z"
          fill="#E6EFE9"
          strokeWidth="1.5"
        />
        <path
          d="M224.8 45.8 C229 45.4 233 46.1 237.2 45.7 L237 50.4 C233 50.8 229 50.1 225 50.5 Z"
          fill="#1F5C43"
        />
      </g>
      <g>
        <path
          d="M140 57 C132.6 65 126.6 73.4 127.2 81.6 C127.8 91.6 152.4 91.8 152.8 81.4 C153.2 73.2 147.4 65 140 57 Z"
          stroke="#7A4B00"
          strokeWidth="5"
        />
        <path
          d="M140 57 C132.6 65 126.6 73.4 127.2 81.6 C127.8 91.6 152.4 91.8 152.8 81.4 C153.2 73.2 147.4 65 140 57 Z"
          stroke="#F2B632"
          strokeWidth="2.5"
        />
        <path
          d="M140 44.6 C144.8 44.4 146.2 47.8 146 52 C146.1 56.6 144.6 59.4 140 59.4 C135.4 59.5 133.9 56.4 134 52 C133.9 47.6 135.4 44.7 140 44.6 Z"
          fill="#F2B632"
          stroke="#1F5C43"
          strokeWidth="2"
        />
        <path
          d="M134.6 52 C138.2 51.5 141.8 49.6 144.8 47 M135.4 57.2 C139.4 56.5 143 54.6 145.8 51.8"
          stroke="#1F5C43"
          strokeWidth="1.5"
        />
        <path
          d="M124.4 98 C122.8 100 121.4 101.8 119.6 103.6 M140 101.4 C140.2 104 139.8 106.4 140 109 M155.6 98 C157.2 100 158.6 101.8 160.4 103.6"
          stroke="#F2B632"
          strokeWidth="2.5"
        />
      </g>
    </svg>
  )
}

export function EmptySearchIllustration({ className }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="76"
      height="56"
      viewBox="0 0 76 56"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <g stroke="#1C1B18" strokeWidth="1.75">
        <path
          d="M6.6 38 C6.4 32.2 6.8 26.4 6.6 20.6 C11.6 20.2 16.6 20.9 21.6 20.5 C21.9 26.4 21.4 32.2 21.6 38 Z"
          fill="#F8F5EF"
        />
        <path d="M14 20.6 L14 26" stroke="#1F5C43" />
        <path
          d="M59 9.4 C59.1 12 58.8 14.2 58 16.2 C56.8 18.4 54.6 19.8 54.6 23 C54.8 28 54.4 33 54.6 38 L69.4 38 C69.6 33 69.2 28 69.4 23 C69.4 19.8 67.2 18.4 66 16.2 C65.2 14.2 64.9 12 65 9.4 Z"
          fill="#E6EFE9"
        />
        <path d="M58 9.4 C60.6 9.1 63.4 9.6 66 9.3" />
        <path d="M3 38.6 C26 38 50 39.2 73 38.5" />
        <path d="M8.6 39 L8.4 51 M67.4 39 L67.6 51" />
      </g>
      <path
        d="M28 36 C27.7 28 28.3 19.4 28 11.4 C28 9.4 29 8.4 31 8.4 C35.6 8.2 40.4 8.6 45 8.4 C47 8.4 48 9.4 48 11.4 C48.3 19.4 47.7 28 48 36"
        fill="#FFF8E1"
        stroke="#8A8377"
        strokeWidth="1.5"
        strokeDasharray="2 3.5"
      />
      <path
        d="M33.8 18.4 C34 15.4 35.8 13.8 38.2 13.8 C40.8 13.8 42.6 15.6 42.4 18 C42.2 21 38.2 21.6 38.2 25.6 M38.2 30.6 L38.25 30.7"
        stroke="#1F5C43"
        strokeWidth="2.5"
      />
      <g stroke="#1C1B18">
        <path
          d="M26.6 42.2 C34.2 41.8 41.8 42.6 49.4 42.1 C49.7 45.8 49.2 49.6 49.4 53.3 C41.8 53.7 34.2 52.9 26.6 53.4 C26.3 49.7 26.8 45.9 26.6 42.2 Z"
          fill="#F2B632"
          strokeWidth="1.5"
        />
        <path
          d="M31 45.4 L31 50.2 M37 45.4 L37 50.2 M45 45.4 L45 50.2"
          strokeWidth="1.25"
        />
        <path d="M34 45.6 L34 50 M41 45.6 L41 50" strokeWidth="2" />
      </g>
    </svg>
  )
}

export function PeelingTagIllustration({ className }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="64"
      height="56"
      viewBox="0 0 64 56"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <g stroke="#1C1B18" strokeWidth="1.75">
        <path
          d="M23 17 C28.8 19.6 34.6 22.6 40 25.8 C40.3 31.6 39.7 37.6 40 43.4 C34.5 46.9 28.8 50 23 53 C17.2 50.1 11.5 46.9 6 43.4 C5.7 37.6 6.3 31.6 6 25.8 C11.4 22.5 17.1 19.6 23 17 Z"
          fill="#F8F5EF"
        />
        <path
          d="M23 17 C28.8 19.6 34.6 22.6 40 25.8 C34.5 29.2 28.8 32.2 23 35 C17.2 32.3 11.5 29.2 6 25.8 C11.4 22.5 17.1 19.6 23 17 Z"
          fill="#E6EFE9"
        />
        <path d="M23 35 C23.3 41 22.7 47 23 53" />
      </g>
      <path
        d="M10 37.6 C11.3 39.2 12.4 40.8 13.4 42.8 C14.8 40.6 16.6 38.8 19 37.4"
        stroke="#1F5C43"
        strokeWidth="2.25"
      />
      <path
        d="M27.6 38.6 L35.6 34.2 L35.6 40.4 L27.6 44.8 Z"
        stroke="#8A8377"
        strokeWidth="1.25"
        strokeDasharray="1.5 2.5"
      />
      <g stroke="#1C1B18" strokeWidth="1.5">
        <path
          d="M38.8 15.4 C43.2 11.8 47.6 8.2 52.2 4.8 C54.8 4.9 57.4 5.4 60 6.2 C60.6 8.8 60.8 11.4 60.6 14 C56 17.4 51.6 21 47 24.4 C45.8 22.6 44.6 21 43.2 19.6 C41.8 18.2 40.4 16.8 38.8 15.4 Z"
          fill="#F2B632"
        />
        <path
          d="M47 24.4 C46.6 21.8 46.4 19.6 46.8 17.2 C44 17.2 41.4 16.6 38.8 15.4 C40.6 19 43.4 22 47 24.4 Z"
          fill="#FFF8E1"
        />
        <path
          d="M55.8 8.4 C57 8.4 57.6 9.2 57.5 10 C57.6 11 56.9 11.6 55.8 11.6 C54.8 11.6 54.2 11 54.2 10 C54.2 9 54.8 8.4 55.8 8.4 Z"
          fill="#FFFFFF"
          strokeWidth="1.25"
        />
      </g>
      <path
        d="M46.4 34.6 C49.4 33.6 51.6 31.6 53 28.8 M45.4 29.8 C47 29.2 48.2 28.2 49 26.8"
        stroke="#1F5C43"
        strokeWidth="1.75"
      />
    </svg>
  )
}

/**
 * Static generic Quipu cord ("todo -> parte -> unidad") for the product drawer.
 * Intentionally static per design decision; scales cleanly for 1..N presentations.
 */
export function PresentationCord({
  conversionFactors,
}: {
  conversionFactors: string[]
}) {
  const count = conversionFactors.length
  if (count === 0) return null

  const step = 75
  const height = count === 1 ? 64 : 64 + (count - 1) * step

  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="56"
      height={height}
      viewBox={`0 0 56 ${height}`}
      fill="none"
      aria-hidden="true"
      className="shrink-0 select-none"
    >
      {/* Top loop (gaza) */}
      <path
        d="M30 19 C30 14 26.4 11.6 26.7 7.8 C27 4.4 33 4.3 33.3 7.7 C33.6 11.5 30 14 30 19"
        stroke="#1F5C43"
        strokeWidth="2.25"
        strokeLinecap="round"
        strokeLinejoin="round"
      />

      {/* Connecting cord segments with Maiz knot and step ratio */}
      {conversionFactors.slice(0, -1).map((factor, idx) => {
        const nextFactor = conversionFactors[idx + 1]
        const ratio = computeFactorStepRatio(factor, nextFactor)
        const offsetY = idx * step
        return (
          <g key={`seg-${idx}`} transform={`translate(0 ${offsetY})`}>
            <g
              stroke="#1F5C43"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path
                d="M30 43 C30 57 13 58 13 70.5 C13 82 29.6 80 30 92"
                strokeWidth="2.25"
              />
              <path
                d="M25.4 87.4 C27.2 88.8 28.8 90.5 30 92.6 C31 90.4 32.5 88.5 34.4 87"
                strokeWidth="2.25"
              />
              <path
                d="M13 64.3 C16.6 64.1 17.6 66.9 17.4 70.5 C17.5 74.3 16.4 76.7 13 76.7 C9.6 76.8 8.5 74.1 8.6 70.5 C8.5 66.7 9.6 64.4 13 64.3 Z"
                fill="#F2B632"
                strokeWidth="1.75"
              />
              <path
                d="M9 70.5 C11.8 70.1 14.4 68.5 16.6 66.4"
                strokeWidth="1.5"
              />
              <path
                d="M9.6 75 C12.6 74.4 15.4 72.7 17.3 70.4"
                strokeWidth="1.5"
              />
            </g>
            <text
              x="36"
              y="75"
              textAnchor="middle"
              fill="#1F5C43"
              fontSize="14"
              fontWeight="800"
              style={{ fontVariantNumeric: 'tabular-nums' }}
            >
              {ratio}
            </text>
          </g>
        )
      })}

      {/* Nodes: first = todo, middle = parte, last = unidad */}
      {conversionFactors.map((_, idx) => {
        const isLast = idx === count - 1
        const isFirst = idx === 0 && count > 1
        const y = idx * step

        if (isLast) {
          return (
            <g
              key={`node-${idx}`}
              transform={`translate(0 ${y - 150})`}
              stroke="#1C1B18"
              strokeWidth="1.75"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path
                d="M30 172 C33.4 173.6 36.8 175.4 40 177.4 C40.2 181.2 39.8 184.9 40 188.6 C36.8 190.6 33.4 192.4 30 194 C26.6 192.5 23.2 190.7 20 188.6 C19.8 184.9 20.2 181.1 20 177.4 C23.2 175.4 26.5 173.6 30 172 Z"
                fill="#F2B632"
              />
              <path d="M20 177.4 C23.3 179.4 26.6 181.2 30 182.8 C33.3 181 36.7 179.3 40 177.4" />
              <path d="M30 182.8 C30.2 186.6 29.8 190.3 30 194" />
            </g>
          )
        }

        if (isFirst) {
          return (
            <g
              key={`node-${idx}`}
              transform={`translate(0 ${y})`}
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path
                d="M30 17 C34.8 19.2 39.4 21.8 44 24.5 C44.3 30 43.8 35.6 44 41 C39.5 43.9 34.7 46.4 30 49 C25.2 46.6 20.6 43.8 16 41 C15.7 35.5 16.2 30 16 24.5 C20.5 21.7 25.2 19.3 30 17 Z"
                fill="#F8F5EF"
              />
              <path
                d="M30 17 C34.8 19.2 39.4 21.8 44 24.5 L44 32.8 C39.4 35.6 34.7 38 30 40.5 C25.2 38.1 20.6 35.5 16 32.8 L16 24.5 C20.5 21.7 25.2 19.3 30 17 Z"
                fill="#F2B632"
              />
              <g stroke="#1C1B18" strokeWidth="1.25">
                <path d="M23 20.8 C27.8 23.1 32.4 25.7 37 28.3 C37.2 33.8 36.8 39.4 37 45" />
                <path d="M37 20.8 C32.4 23.4 27.7 25.8 23 28.3 C22.8 33.9 23.2 39.4 23 45" />
                <path d="M16 32.8 C20.6 35.5 25.2 38.1 30 40.5 C34.7 38 39.4 35.6 44 32.8" />
              </g>
              <g stroke="#1C1B18" strokeWidth="1.75">
                <path d="M30 17 C34.8 19.2 39.4 21.8 44 24.5 C44.3 30 43.8 35.6 44 41 C39.5 43.9 34.7 46.4 30 49 C25.2 46.6 20.6 43.8 16 41 C15.7 35.5 16.2 30 16 24.5 C20.5 21.7 25.2 19.3 30 17 Z" />
                <path d="M16 24.5 C20.6 27.2 25.3 29.7 30 32 C34.6 29.4 39.4 27.1 44 24.5" />
                <path d="M30 32 C30.3 37.6 29.8 43.4 30 49" />
              </g>
            </g>
          )
        }

        return (
          <g
            key={`node-${idx}`}
            transform={`translate(0 ${y - 75})`}
            strokeLinecap="round"
            strokeLinejoin="round"
          >
            <path
              d="M30 96.5 C34.8 98.7 39.4 101.3 44 104 L44 112.3 C39.4 115.1 34.7 117.4 30 119.8 C25.2 117.5 20.6 115 16 112.3 L16 104 C20.5 101.2 25.2 98.8 30 96.5 Z"
              fill="#F8F5EF"
            />
            <path
              d="M30 104 L37 107.8 L37 116 L30 119.8 L23 116 L23 107.8 Z"
              fill="#F2B632"
            />
            <g stroke="#1C1B18" strokeWidth="1.25">
              <path d="M23 100.3 C27.8 102.6 32.4 105.2 37 107.8 C37.2 110.5 36.9 113.3 37 116" />
              <path d="M37 100.3 C32.4 102.9 27.7 105.3 23 107.8 C22.8 110.6 23.1 113.3 23 116" />
            </g>
            <g stroke="#1C1B18" strokeWidth="1.75">
              <path d="M30 96.5 C34.8 98.7 39.4 101.3 44 104 C44.2 106.8 43.8 109.6 44 112.3 C39.4 115.1 34.7 117.4 30 119.8 C25.2 117.5 20.6 115 16 112.3 C15.8 109.5 16.2 106.8 16 104 C20.5 101.2 25.2 98.8 30 96.5 Z" />
              <path d="M16 104 C20.6 106.7 25.3 109.2 30 111.5 C34.6 108.9 39.4 106.6 44 104" />
              <path d="M30 111.5 C30.2 114.3 29.9 117 30 119.8" />
            </g>
          </g>
        )
      })}
    </svg>
  )
}
