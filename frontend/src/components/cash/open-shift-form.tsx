import { useOnError } from '@refinedev/core'
import { type FormEvent, useRef, useState } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { MoneyField } from '@/components/cash/money-field'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import { CASH_OVER_LIMIT, parseCashInput } from '@/lib/cash'
import { isUnconfirmed } from '@/lib/write-errors'
import {
  type CashRegister,
  cashErrorMessage,
  openCashSession,
} from '@/providers/cash-provider'

export function OpenShiftForm({
  register,
  onOpened,
  onStale,
}: {
  register: CashRegister
  onOpened: () => void
  onStale: () => void
}) {
  const { mutate: checkError } = useOnError()
  const [opening, setOpening] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const { cents, overLimit } = parseCashInput(opening)

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setError(null)
    if (cents === null) {
      inputRef.current?.focus()
      return
    }
    setPending(true)
    try {
      await openCashSession(register.id, cents)
      onOpened()
    } catch (err) {
      checkError(err)
      setError(
        isUnconfirmed(err)
          ? 'No sabemos si el turno quedó abierto. Revisa tu conexión e intenta de nuevo.'
          : cashErrorMessage(err),
      )
      // It may be open already, by this attempt or by someone else.
      onStale()
    } finally {
      setPending(false)
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      noValidate
      className="flex max-w-sm flex-col gap-4"
    >
      <MoneyField
        label="Base inicial"
        ref={inputRef}
        value={opening}
        onChange={setOpening}
        disabled={pending}
        help="El efectivo con el que arranca la caja. No se puede cambiar después."
        note={
          <HelpNotePopover title="¿Qué va en la base?">
            El efectivo con el que arrancas para dar vueltas. Suma al esperado
            del cierre.
          </HelpNotePopover>
        }
        error={
          !submitted || cents !== null
            ? undefined
            : overLimit
              ? CASH_OVER_LIMIT
              : 'Escribe la base, o 0 si la caja arranca vacía.'
        }
      />
      {error && <FieldError>{error}</FieldError>}
      <Button type="submit" className="h-11 self-start" disabled={pending}>
        {pending && <Spinner data-icon="inline-start" />}
        Abrir turno
      </Button>
    </form>
  )
}
