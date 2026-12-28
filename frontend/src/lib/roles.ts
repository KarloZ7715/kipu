import type { components } from '@/api/schema'

export type Role = components['schemas']['PrincipalBody']['role']

export const ROLE_LABELS: Record<Role, string> = {
  owner: 'Propietario',
  admin: 'Administrador',
  cashier: 'Cajero',
  warehouse: 'Bodega',
}
