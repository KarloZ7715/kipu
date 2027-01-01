import { DeleteIcon } from 'lucide-react'
import { type FormEvent, useEffect, useId, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useMediaQuery } from '@/hooks/use-media-query'

const KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9']
const KEY_CLASS = 'h-14 text-lg tabular-nums sm:h-11 pointer-coarse:h-14'

export type PinUser = { user_id: string; full_name: string }

/** The first letter of the first two words of a name. */
const initials = (name: string) =>
  name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((word) => Array.from(word)[0] ?? '')
    .join('')
    .toLocaleUpperCase('es-CO')

/**
 * Picks a cashier and takes their PIN. A PIN has 4 to 6 digits, so it is only
 * sent with Enter or the button.
 */
export function PinUnlockForm({
  users,
  defaultUserId,
  submitLabel,
  onUnlock,
}: {
  users: PinUser[]
  defaultUserId: string | null
  submitLabel: string
  /** Resolves to the message to show, or null once unlocked. */
  onUnlock: (userId: string, pin: string) => Promise<string | null>
}) {
  const id = useId()
  const inputRef = useRef<HTMLInputElement>(null)
  const usersRef = useRef<HTMLFieldSetElement>(null)
  // The on-screen keyboard would cover the keypad.
  const isTouch = useMediaQuery('(pointer: coarse)')
  const [userId, setUserId] = useState(
    () =>
      users.find((u) => u.user_id === defaultUserId)?.user_id ??
      users[0]?.user_id ??
      '',
  )
  const [pin, setPin] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const complete = pin.length >= 4

  const type = (next: string) => {
    setPin(next.replace(/\D/g, '').slice(0, 6))
    setError(null)
  }

  // With many cashiers, the one chosen beforehand can start below the fold.
  useEffect(() => {
    usersRef.current
      ?.querySelector('input:checked')
      ?.closest('label')
      ?.scrollIntoView({ block: 'nearest' })
  }, [])

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending || !complete || !userId) return
    setPending(true)
    setError(null)
    const message = await onUnlock(userId, pin)
    setPending(false)
    if (message) {
      setError(message)
      setPin('')
      inputRef.current?.focus()
    }
  }

  return (
    <form onSubmit={handleSubmit} noValidate className="flex flex-col gap-3">
      <fieldset
        ref={usersRef}
        className="flex max-h-40 flex-wrap gap-2 overflow-y-auto p-0.5"
      >
        <legend className="mb-1.5 text-sm font-medium">Cajero</legend>
        {users.map((user) => (
          <label
            key={user.user_id}
            onMouseDown={(e) => e.preventDefault()}
            onClick={(e) => {
              if (e.detail > 0) inputRef.current?.focus()
            }}
            className="group relative flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border border-border bg-card px-3 text-sm font-medium wrap-anywhere has-checked:border-monte has-checked:bg-monte-tint has-checked:font-bold has-checked:text-monte has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
          >
            <input
              type="radio"
              name={`${id}-user`}
              value={user.user_id}
              checked={user.user_id === userId}
              disabled={pending}
              onChange={() => {
                setUserId(user.user_id)
                type('')
              }}
              className="sr-only"
            />
            <span
              aria-hidden="true"
              className="flex size-7 shrink-0 items-center justify-center rounded-full bg-muted text-[11px] font-bold text-foreground group-has-checked:bg-monte group-has-checked:text-primary-foreground"
            >
              {initials(user.full_name)}
            </span>
            {user.full_name}
          </label>
        ))}
      </fieldset>

      <div className="flex flex-col gap-1.5">
        <label htmlFor={`${id}-pin`} className="text-sm font-medium">
          PIN
        </label>
        {/* Not type="password": browsers would offer to save it. */}
        <Input
          id={`${id}-pin`}
          ref={inputRef}
          autoFocus
          value={pin}
          data-pin=""
          inputMode={isTouch ? 'none' : 'numeric'}
          autoComplete="off"
          spellCheck={false}
          enterKeyHint="done"
          readOnly={pending}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? `${id}-error` : undefined}
          onChange={(e) => type(e.target.value)}
          className="h-12 bg-card text-center text-2xl tracking-[0.4em] [-webkit-text-security:disc]"
        />
        {error && <FieldError id={`${id}-error`}>{error}</FieldError>}
      </div>

      {/* Keeps the focus on the field, so Enter still sends the PIN. */}
      <div
        role="group"
        aria-label="Teclado numérico"
        onMouseDown={(e) => e.preventDefault()}
        className="grid grid-cols-3 gap-2"
      >
        {[...KEYS, '', '0'].map((key) =>
          key ? (
            <Button
              key={key}
              type="button"
              variant="outline"
              disabled={pending}
              onClick={() => type(pin + key)}
              className={KEY_CLASS}
            >
              {key}
            </Button>
          ) : (
            <span key="blank" />
          ),
        )}
        <Button
          type="button"
          variant="ghost"
          disabled={pending || !pin}
          onClick={() => type(pin.slice(0, -1))}
          aria-label="Borrar un dígito"
          className={KEY_CLASS}
        >
          <DeleteIcon aria-hidden="true" />
        </Button>
      </div>

      <Button type="submit" className="h-11" disabled={pending || !complete}>
        {pending && <Spinner data-icon="inline-start" />}
        {submitLabel}
      </Button>
    </form>
  )
}
