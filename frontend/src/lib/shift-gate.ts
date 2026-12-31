import type { components } from '@/api/schema'

type CashRegister = components['schemas']['CashRegisterBody']

export type ShiftGate =
  | { kind: 'no-register' }
  | { kind: 'closed'; registers: CashRegister[]; linkedId: string | null }
  // The register of this device is closed while others are open.
  | {
      kind: 'linked-closed'
      register: CashRegister
      closed: CashRegister[]
      open: CashRegister[]
    }
  | { kind: 'choose'; open: CashRegister[] }
  | { kind: 'ready'; register: CashRegister; open: CashRegister[] }

/**
 * What the point of sale can do with the registers, given the saved choice and
 * the register the trusted device is linked to, if any. A saved register that is
 * open wins, so a cashier who moved to another one stays there.
 */
export function resolveShiftGate(
  all: readonly CashRegister[],
  rememberedId: string | null,
  deviceRegisterId: string | null = null,
): ShiftGate {
  const registers = all.filter((r) => r.is_active || r.open_session)
  if (registers.length === 0) return { kind: 'no-register' }
  const linked = registers.find((r) => r.id === deviceRegisterId)
  const open = registers.filter((r) => r.open_session)
  if (open.length === 0) {
    return { kind: 'closed', registers, linkedId: linked?.id ?? null }
  }
  const remembered = open.find((r) => r.id === rememberedId)
  if (remembered) return { kind: 'ready', register: remembered, open }
  if (linked) {
    return linked.open_session
      ? { kind: 'ready', register: linked, open }
      : {
          kind: 'linked-closed',
          register: linked,
          closed: registers.filter((r) => !r.open_session),
          open,
        }
  }
  return open.length === 1
    ? { kind: 'ready', register: open[0], open }
    : { kind: 'choose', open }
}
