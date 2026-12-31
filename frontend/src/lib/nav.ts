import type { Role } from '@/lib/roles'

export type NavId =
  | 'sell'
  | 'cash'
  | 'inventory'
  | 'purchases'
  | 'catalog'
  | 'more'

export type NavItem = {
  id: NavId
  label: string
  /** Missing for "Más", which opens a sheet. */
  to?: string
}

const SELL: NavItem = { id: 'sell', label: 'Vender', to: '/vender' }
const CASH: NavItem = { id: 'cash', label: 'Caja', to: '/caja' }
const INVENTORY: NavItem = {
  id: 'inventory',
  label: 'Inventario',
  to: '/inventario/alertas',
}
const PURCHASES: NavItem = { id: 'purchases', label: 'Compras', to: '/compras' }
const CATALOG: NavItem = {
  id: 'catalog',
  label: 'Catálogo',
  to: '/catalogo/productos',
}
const MORE: NavItem = { id: 'more', label: 'Más' }

const BOTTOM_NAV: Record<Role, NavItem[]> = {
  owner: [SELL, CASH, INVENTORY, MORE],
  admin: [SELL, CASH, INVENTORY, MORE],
  cashier: [SELL, CASH, CATALOG],
  warehouse: [INVENTORY, PURCHASES, CATALOG],
}

export function bottomNavItems(role: Role): NavItem[] {
  return BOTTOM_NAV[role]
}

const PREFIXES: Record<NavId, string[]> = {
  sell: ['/vender'],
  cash: ['/caja'],
  inventory: ['/inventario'],
  purchases: ['/compras'],
  catalog: ['/catalogo'],
  more: ['/catalogo', '/compras', '/negocio', '/reportes'],
}

export function isNavActive(id: NavId, pathname: string): boolean {
  return PREFIXES[id].some(
    (prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`),
  )
}

/** Where each role starts. */
export function homePath(role: Role): string {
  return role === 'warehouse' ? '/inventario/alertas' : '/vender'
}
