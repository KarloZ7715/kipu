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

export function Knot({ fill = '#F2B632' }: { fill?: string }) {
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
        fill={fill}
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

/** Inventario > Alertas: the counter bell, just rung. */
export function AlertsIcon({ active = false }: { active?: boolean }) {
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
        <path d="M3.2 13.6 C3.3 8.9 6 6.3 9.8 6.3 C13.6 6.3 16.2 8.9 16.4 13.5" />
        <path d="M9.8 6.2 L9.8 3.9 M8.1 3.6 C9.2 3.4 10.4 3.7 11.5 3.5" />
        <path d="M1.9 13.7 C7.2 13.4 12.4 13.9 17.7 13.6" />
        <path d="M3.7 16.9 C7.8 16.6 11.8 17.1 15.9 16.8" />
      </g>
      <path d="M14.9 3 C16.3 3.7 17.4 4.8 18 6.3" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Inventario > Conteo: a tally on the clipboard, closed by its fifth stroke. */
export function CountIcon({ active = false }: { active?: boolean }) {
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
        <path d="M7 3.9 C6 3.9 5.2 3.8 4.4 3.9 C3.6 3.9 3.1 4.4 3.1 5.2 C3.3 9 2.9 12.8 3.1 16.4 C3.1 17.2 3.6 17.7 4.4 17.7 C8.2 17.9 11.9 17.5 15.6 17.7 C16.4 17.7 16.9 17.2 16.9 16.4 C16.7 12.8 17.1 9 16.9 5.2 C16.9 4.4 16.4 3.9 15.6 3.9 C14.8 3.8 14 3.9 13 3.9" />
        <path d="M7.1 2.4 C9 2.2 11 2.5 12.9 2.3 C13.1 3.4 12.9 4.5 13 5.6 C11 5.8 9 5.5 7 5.7 C6.9 4.6 7.2 3.5 7.1 2.4 Z" />
        <path d="M7 9.3 C7.1 11.1 6.9 12.8 7 14.6 M10 9.2 C9.9 11 10.1 12.8 10 14.6 M13 9.3 C13.1 11.1 12.9 12.8 13 14.6" />
      </g>
      <path d="M5.4 13.5 C8.4 12.4 11.6 11.5 14.6 10.3" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Caja > Ventas: a receipt torn off the roll. */
export function ReceiptIcon({ active = false }: { active?: boolean }) {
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
        <path d="M4.6 2.6 C8.2 2.4 11.8 2.7 15.4 2.5 C15.6 7.4 15.3 12.3 15.5 17.2 L13.3 15.7 L11.1 17.3 L8.9 15.7 L6.7 17.3 L4.5 15.8 C4.7 11.4 4.4 7 4.6 2.6 Z" />
        <path d="M7.3 6.2 C9.1 6 10.9 6.3 12.7 6.1 M7.3 9.2 C8.4 9.1 9.5 9.3 10.6 9.2" />
      </g>
      <path d="M7.4 12.3 C9.2 12.1 11 12.4 12.8 12.2" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Negocio > Perfil fiscal: the registration paper with its seal. */
export function FiscalIcon({ active = false }: { active?: boolean }) {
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
        <path d="M9.6 17.4 C8 17.5 6.2 17.3 4.5 17.4 C3.6 17.4 3.1 16.9 3.1 16 C3.3 12 2.9 8 3.1 4 C3.1 3.1 3.6 2.6 4.5 2.6 C6.7 2.4 9 2.7 11.2 2.6 L15.4 6.8 C15.5 7.6 15.4 8.3 15.4 9" />
        <path d="M11.2 2.7 C11.3 4 11.1 5.4 11.3 6.7 C12.6 6.9 14 6.7 15.3 6.8" />
        <path d="M6.2 10 C7.5 9.8 8.8 10.1 10 9.9 M6.2 13.2 C7 13.1 7.8 13.3 8.6 13.2" />
        <path d="M12.8 17 L12.5 18.8 M16 17 L16.3 18.7" />
      </g>
      <path d="M14.4 11.6 C16 11.6 16.9 12.6 16.9 14 C16.9 15.5 15.9 16.4 14.4 16.4 C12.9 16.4 12 15.5 12 14 C12 12.6 12.9 11.6 14.4 11.6 Z" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Negocio > Descuentos: a price tag with its string. */
export function DiscountIcon({ active = false }: { active?: boolean }) {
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
        <path d="M9.4 3.1 C11.8 2.9 14.2 3.2 16.6 3 C16.9 5.5 16.7 8 16.8 10.4 L10.4 16.9 C9.8 17.4 9.1 17.4 8.5 16.9 L3 11.3 C2.5 10.7 2.5 10 3 9.4 Z" />
        <path d="M13.4 5.6 C14.1 5.6 14.5 6 14.5 6.6 C14.5 7.3 14 7.6 13.4 7.6 C12.8 7.6 12.4 7.2 12.4 6.6 C12.4 6 12.8 5.6 13.4 5.6 Z" />
      </g>
      <path d="M7 10.2 C8 11.1 8.9 12.1 9.9 13" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Negocio > Usuarios: two people behind the counter, one with a name badge. */
export function UsersIcon({ active = false }: { active?: boolean }) {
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
        <path d="M7.4 3.5 C9.2 3.4 10.3 4.7 10.3 6.4 C10.3 8.2 9.2 9.4 7.4 9.4 C5.6 9.4 4.5 8.2 4.5 6.4 C4.5 4.7 5.6 3.5 7.4 3.5 Z" />
        <path d="M1.9 16.8 C2 13.6 4 12 7.4 12 C10.8 12 12.8 13.6 12.9 16.8 C9.2 17 5.6 16.6 1.9 16.8 Z" />
        <path d="M13 3.7 C14.6 3.8 15.6 4.9 15.6 6.5 C15.6 8 14.6 9.1 13.1 9.2" />
        <path d="M14.9 12.1 C17 12.6 18.1 14.2 18.2 16.7" />
      </g>
      <path d="M6 14.6 C6.9 14.4 7.9 14.7 8.8 14.5" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Negocio > Equipos: the counter monitor with a small device beside it. */
export function DevicesIcon({ active = false }: { active?: boolean }) {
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
        <path d="M9.6 13.3 C7.6 13.4 5.6 13.2 3.6 13.3 C2.7 13.3 2.2 12.8 2.2 11.9 C2.4 9.3 2 6.8 2.2 4.3 C2.2 3.4 2.7 2.9 3.6 2.9 C7.4 2.7 11.2 3 15 2.8 C15.9 2.8 16.4 3.3 16.4 4.2 L16.4 5.4" />
        <path d="M7.4 13.4 L7.3 16.8 M4.6 17 C6.3 16.8 7.9 17.1 9.6 16.9" />
        <path d="M13.7 8.2 C14.7 8.1 15.7 8.3 16.7 8.2 C17.5 8.2 17.9 8.6 17.9 9.4 C17.8 11.6 18 13.7 17.9 15.9 C17.9 16.7 17.5 17.1 16.7 17.1 C15.7 17.2 14.7 17 13.7 17.1 C12.9 17.1 12.5 16.7 12.5 15.9 C12.6 13.7 12.4 11.6 12.5 9.4 C12.5 8.6 12.9 8.2 13.7 8.2 Z" />
      </g>
      <path d="M5.4 8.2 C6.6 8 7.8 8.4 9 8.1" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Vender: a shopping bag standing on the counter. */
export function SellIcon({ active = false }: { active?: boolean }) {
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
        <path d="M4.5 6.6 C8.2 6.4 11.8 6.8 15.5 6.5 C15.8 9.6 16.2 12.6 16.5 15.7 C12.2 16 7.9 15.5 3.6 15.8 C3.8 12.7 4.2 9.7 4.5 6.6 Z" />
        <path d="M7.2 8.6 C7 5.5 7.6 2.6 10 2.6 C12.4 2.5 13 5.4 12.8 8.5" />
        <path d="M1.8 18 C7.2 17.7 12.8 18.3 18.2 17.9" />
      </g>
      <path d="M7.6 12.1 C9.2 11.9 10.8 12.3 12.4 12" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** The mobile "Más": three knots on a cord. */
export function MoreIcon({ active = false }: { active?: boolean }) {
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
        <path d="M1.8 10.2 L2.4 10.1 M7.2 10 L7.9 10.1 M12.1 10.1 L12.8 10" />
        <path d="M4.8 8 C6.1 7.9 6.9 8.8 6.8 10 C6.9 11.3 6 12.1 4.8 12.1 C3.5 12.2 2.7 11.2 2.8 10 C2.7 8.8 3.6 8 4.8 8 Z M15.2 8 C16.5 7.9 17.3 8.8 17.2 10 C17.3 11.3 16.4 12.1 15.2 12.1 C13.9 12.2 13.1 11.2 13.2 10 C13.1 8.8 14 8 15.2 8 Z" />
      </g>
      <path d="M10 8.2 C11.2 8.1 11.9 9 11.8 10 C11.9 11.1 11.1 11.9 10 11.9 C8.9 12 8.1 11.1 8.2 10 C8.1 9 8.9 8.2 10 8.2 Z" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Caja > Turno: the register with its drawer. */
export function TillIcon({ active = false }: { active?: boolean }) {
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
        <path d="M4.6 9.6 C4.7 7.6 4.5 5.6 4.7 3.6 C8.2 3.4 11.8 3.7 15.3 3.5 C15.5 5.5 15.3 7.6 15.4 9.6" />
        <path d="M2.7 9.7 C7.6 9.5 12.4 9.8 17.3 9.6 C17.5 12.1 17.2 14.6 17.4 17 C12.5 17.2 7.5 16.9 2.6 17.1 C2.5 14.6 2.8 12.2 2.7 9.7 Z" />
        <path d="M7.4 6.5 C9.1 6.4 10.9 6.6 12.6 6.5" />
      </g>
      <path d="M8.2 13.4 C9.4 13.2 10.6 13.5 11.8 13.3" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

/** Caja > Turnos: the hours of a shift, closed with a check. */
export function ShiftsIcon({ active = false }: { active?: boolean }) {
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
        <path d="M16.3 8.6 C15.8 4.9 13.1 2.6 9.5 2.6 C5.5 2.5 2.6 5.5 2.6 9.5 C2.5 13.6 5.4 16.5 9.4 16.5" />
        <path d="M9.5 5.9 C9.6 7.2 9.4 8.5 9.5 9.8 C10.3 10.3 11 10.8 11.8 11.2" />
      </g>
      <path d="M11.7 15.1 C12.6 15.7 13.3 16.4 13.9 17.3 C14.9 15.3 16.3 13.6 18 12.3" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

export function ReportsIcon({ active = false }: { active?: boolean }) {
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
        <path d="M2.8 17 C7.6 16.7 12.4 17.3 17.2 16.9" />
        <path d="M5 14 L5.1 10.4 M10 14 L10 6.8 M15 14 L14.9 8.8" />
      </g>
      <path d="M4.6 6.6 C6.6 5.4 8.2 4 10 2.8 C11.6 3.6 13.2 4.4 15 5" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

export function ProductReportIcon({ active = false }: { active?: boolean }) {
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
        <path d="M3.4 6.8 C5.6 5.7 7.8 4.5 10 3.2 C12.2 4.5 14.4 5.7 16.6 6.8 C16.7 9 16.5 11.2 16.6 13.4 C14.4 14.6 12.2 15.8 10 17 C7.8 15.8 5.6 14.6 3.4 13.4 C3.3 11.2 3.5 9 3.4 6.8 Z" />
        <path d="M3.4 6.8 C5.6 8 7.8 9.2 10 10.3 C12.2 9.2 14.4 8 16.6 6.8 M10 10.3 L10 17" />
      </g>
      <path d="M6.7 5.2 C8.9 6.3 11.1 7.5 13.3 8.6" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

export function UnsoldIcon({ active = false }: { active?: boolean }) {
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
        <path d="M10 3.2 C14 3.1 16.9 6 16.8 10 C16.9 14 14 16.9 10 16.8 C6 16.9 3.1 14 3.2 10 C3.1 6 6 3.1 10 3.2 Z" />
      </g>
      <path d="M8 7.6 L8.1 12.4 M12 7.6 L11.9 12.4" stroke="#F2B632" strokeWidth="2" />
    </svg>
  )
}

export function StockValueIcon({ active = false }: { active?: boolean }) {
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
        <path d="M4 4.2 C4.2 8.2 3.9 12.2 4 16.4 M16 4.2 C15.8 8.2 16.1 12.2 16 16.4" />
        <path d="M2.8 5.2 C7.6 4.9 12.4 5.5 17.2 5.1 M2.8 11.2 C7.6 10.9 12.4 11.5 17.2 11.1" />
        <path d="M7 11 L7 8.2 L10 8.2 L10 11" />
      </g>
      <path d="M6.6 14.5 C8.9 14.2 11.1 14.8 13.4 14.4" stroke="#F2B632" strokeWidth="2" />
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

/**
 * No product matches the search or filters: the goods on the shelf were pushed to both sides
 * to look for it, and only its place is left, with its price tag still hanging from the rail.
 */
export function EmptySearchIllustration({ className }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width="272"
      height="172"
      viewBox="0 0 272 172"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className ? `kx-ill ${className}` : 'kx-ill'}
    >
      <path
        d="M14 160 C92 158.9 180 161.1 258 159.8"
        stroke="#1C1B18"
        strokeWidth={1.75}
      />

      {/* The place of the product that is not there */}
      <g className="nm-place">
        <path
          d="M108.4 31 C126.6 30.3 145.4 31.6 163.6 30.9 C164 34.6 163.8 38.4 164 42 C166 60 165.8 80 165.5 100 L106.5 100 C106.2 80 106 60 108 42 C108.2 38.4 108 34.6 108.4 31 Z"
          fill="#FFF8E1"
          stroke="#8A8377"
          strokeWidth={1.5}
          strokeDasharray="2 3.5"
        />
        <path
          d="M109 42 C127 41.4 145 42.6 163 41.9"
          stroke="#DCD6CA"
          strokeWidth={2}
        />
        <path
          d="M118 60 C124 59.5 130 60.5 136 60"
          stroke="#1F5C43"
          strokeWidth={2.25}
          strokeDasharray="3 4.5"
        />
        <path
          d="M118 71.4 C130 70.8 142 72 154 71.4 M118 82 C126 81.5 134 82.5 142 82"
          stroke="#DCD6CA"
          strokeWidth={2}
        />
      </g>

      {/* Goods pushed to the left */}
      <g className="nm-aside nm-left" stroke="#1C1B18" strokeWidth={1.75}>
        <g className="nm-rock">
          <path
            d="M35.8 27 C36 35 35.6 41 34.4 46 C32.4 51.6 28.8 55 28.8 62.4 L29 100 L53 100 L53.2 62.4 C53.2 55 49.6 51.6 47.6 46 C46.4 41 46 35 46.2 27 Z"
            fill="#1F5C43"
          />
          <path
            d="M28.9 62 C37 61.4 45 62.6 53.1 61.9 L53.1 80 C45 80.6 37 79.4 28.9 80.1 Z"
            fill="#F8F5EF"
            strokeWidth={1.5}
          />
          <path
            d="M34.8 20.6 C39 20.1 43 21.1 47.2 20.6 L46.8 27 C43 27.4 39 26.6 35.2 27.1 Z"
            fill="#F2B632"
          />
        </g>
        <path
          d="M60.6 56 C69.6 53.6 83.6 53.6 92.6 56 L92.8 100 L60.4 100 Z"
          fill="#FFFFFF"
        />
        <path
          d="M60.6 56 C60.6 51.4 92.6 51.4 92.6 56 C92.6 60.6 60.6 60.6 60.6 56 Z"
          fill="#E6EFE9"
        />
        <path
          d="M60.5 68 C69.6 70.8 83.6 70.8 92.6 68 L92.7 88 C83.6 90.8 69.6 90.8 60.5 88 Z"
          fill="#F2B632"
          strokeWidth={1.5}
        />
      </g>

      {/* Goods pushed to the right; the packet has nothing beside it and leans on the box */}
      <g className="nm-aside nm-right" stroke="#1C1B18" strokeWidth={1.75}>
        <path
          d="M216.4 24.4 C223 23.8 230 25 236.6 24.4 C239 27 239.4 30 239.2 33 L239 44 L214 44 L213.8 33 C213.6 30 214 27 216.4 24.4 Z"
          fill="#E6EFE9"
        />
        <path
          d="M215 18 C222.6 17.5 230.4 18.5 238 18 L237.8 24.4 C230.4 24.9 222.6 23.9 215.2 24.5 Z"
          fill="#1F5C43"
        />
        <path
          d="M208.4 44 C220.4 43.4 232.4 44.6 244.4 43.9 C244.9 62 244.2 81 244.5 100 L208.3 100 C208 81 208.8 62 208.4 44 Z"
          fill="#F8F5EF"
        />
        <path
          d="M208.4 58 C220.4 57.4 232.4 58.6 244.5 57.9 L244.5 80 C232.4 80.6 220.4 79.4 208.3 80.1 Z"
          fill="#1F5C43"
          strokeWidth={1.5}
        />
        <path
          d="M216 69 C222.8 68.5 230 69.5 236.8 69"
          stroke="#F2B632"
          strokeWidth={2.5}
        />
        <g transform="rotate(16 192.4 100)">
          <g className="nm-tip">
            <path
              d="M177.6 46 L180.1 43.4 L182.6 46 L185 43.4 L187.5 46 L190 43.4 L192.4 46 C192.8 63 192.2 81 192.4 100 L177.5 100 C177.2 81 177.9 63 177.6 46 Z"
              fill="#FFFFFF"
            />
            <path
              d="M177.5 64 C182.4 63.6 187.6 64.4 192.5 64 L192.4 86 C187.6 86.4 182.4 85.6 177.4 86 Z"
              fill="#F2B632"
              strokeWidth={1.5}
            />
            <path
              d="M182.4 52.4 L182.4 58 M187.6 52.4 L187.6 58 M182.4 91.4 L182.4 95 M187.6 91.4 L187.6 95"
              stroke="#8A8377"
              strokeWidth={1.5}
            />
          </g>
        </g>
      </g>

      {/* Shelf: board, price rail and sides */}
      <g stroke="#1C1B18" strokeWidth={1.75}>
        <path
          d="M22 100 C98 99 174 101.2 250 99.9 L250.2 109 C174 110 98 108 21.9 109.1 Z"
          fill="#F8F5EF"
        />
        <path
          d="M22 109 C98 108.2 174 110 250 109 L250.1 121 C174 121.9 98 119.9 21.9 121.1 Z"
          fill="#1F5C43"
        />
        <path
          d="M66 108 C73 107.6 80 108.4 87 108 L87.1 124.6 C80 125 73 124.2 65.9 124.7 Z M215 108 C222 107.6 229 108.4 236 108 L236.1 124.6 C229 125 222 124.2 214.9 124.7 Z"
          fill="#FFFFFF"
          strokeWidth={1.5}
        />
        <path
          d="M16.4 78 C16.6 74.6 23.8 74.6 24 78 C24.4 105 23.8 132 24.2 159.7 L16.2 159.8 C15.9 132 16.7 105 16.4 78 Z M248.4 78 C248.6 74.6 255.8 74.6 256 78 C256.4 105 255.8 132 256.2 159.8 L248.2 159.9 C247.9 132 248.7 105 248.4 78 Z"
          fill="#F8F5EF"
        />
      </g>
      <path
        d="M71 114 L79 113.9 M220 114 L228 113.9"
        stroke="#8A8377"
        strokeWidth={1.5}
      />
      <path
        d="M71 119.4 L82 119.3 M220 119.4 L231 119.3"
        stroke="#1F5C43"
        strokeWidth={2}
      />

      {/* Its price tag */}
      <g className="pc-swing nm-tag">
        <path
          d="M136 114.6 C135.6 119 136.4 123 136 128.4"
          stroke="#F2B632"
          strokeWidth={2}
        />
        <path
          d="M113 124.4 C128 123.8 144 125 159 124.3 C161 124.4 162 125.4 162 127.4 C162.4 135 161.8 143 162.1 150.6 C162.1 152.6 161 153.6 159 153.6 C144 154.2 128 153 113 153.7 C111 153.7 110 152.6 110 150.6 C109.6 143 110.3 135 110 127.4 C110 125.4 111 124.5 113 124.4 Z"
          fill="#F2B632"
          stroke="#1C1B18"
          strokeWidth={1.75}
        />
        <path d="M136 127.4 L136.1 127.5" stroke="#1C1B18" strokeWidth={3} />
        <path
          d="M117 133 L155 132.8 L155.1 148.6 L116.9 148.8 Z"
          fill="#FFFFFF"
          stroke="#1C1B18"
          strokeWidth={1.25}
        />
        <path
          d="M122 136.4 L122 145.4 M129.4 136.4 L129.4 145.4 M136.6 136.4 L136.6 145.4 M146 136.4 L146 145.4"
          stroke="#1C1B18"
          strokeWidth={2}
          strokeLinecap="butt"
        />
        <path
          d="M125.4 136.4 L125.4 145.4 M132.6 136.4 L132.6 145.4 M140 136.4 L140 145.4 M142.6 136.4 L142.6 145.4 M150 136.4 L150 145.4"
          stroke="#1C1B18"
          strokeWidth={1}
          strokeLinecap="butt"
        />
      </g>
      <path
        d="M136 112.4 C137.6 112.3 138.4 113.3 138.3 114.7 C138.4 116.2 137.5 117 136 117 C134.5 117.1 133.6 116.1 133.7 114.7 C133.6 113.3 134.5 112.4 136 112.4 Z"
        fill="#1C1B18"
      />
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
