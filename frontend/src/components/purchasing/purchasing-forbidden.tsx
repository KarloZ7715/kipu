import { RestrictedAccess } from '@/components/state-blocks'

/** Shown to cashiers, who cannot see purchases or suppliers. */
export function PurchasingForbidden() {
  return (
    <RestrictedAccess title="Sin acceso a compras">
      Solo propietario, administrador o bodega pueden ver y registrar compras.
    </RestrictedAccess>
  )
}
