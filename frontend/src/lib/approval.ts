/** Kept only in component state: a PIN is never stored. */
export type Approval = { userId: string; pin: string }

export const EMPTY_APPROVAL: Approval = { userId: '', pin: '' }

export function approvalErrors({ userId, pin }: Approval) {
  return {
    userId: userId ? undefined : 'Elige quién aprueba.',
    pin: /^\d{6}$/.test(pin) ? undefined : 'El PIN tiene 6 números.',
  }
}
