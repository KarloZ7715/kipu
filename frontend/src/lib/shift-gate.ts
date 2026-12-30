import type { components } from '@/api/schema'

type CashRegister = components['schemas']['CashRegisterBody']

export type ShiftGate =
  | { kind: 'no-register' }
  | { kind: 'closed'; registers: CashRegister[] }
  | { kind: 'choose'; open: CashRegister[] }
  | { kind: 'ready'; register: CashRegister; open: CashRegister[] }

/** What the point of sale can do with the registers, given the saved choice. */
export function resolveShiftGate(
  all: readonly CashRegister[],
  rememberedId: string | null,
): ShiftGate {
  const registers = all.filter((r) => r.is_active || r.open_session)
  if (registers.length === 0) return { kind: 'no-register' }
  const open = registers.filter((r) => r.open_session)
  if (open.length === 0) return { kind: 'closed', registers }
  const register =
    open.find((r) => r.id === rememberedId) ??
    (open.length === 1 ? open[0] : undefined)
  return register
    ? { kind: 'ready', register, open }
    : { kind: 'choose', open }
}
