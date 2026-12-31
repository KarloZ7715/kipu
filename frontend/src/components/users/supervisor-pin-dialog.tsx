import { useOnError } from '@refinedev/core'
import { Eye, EyeOff } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { cn } from '@/lib/utils'
import {
  type MyPinField,
  type User,
  mapMyPinError,
  setMyPin,
  validateSupervisorPin,
} from '@/providers/users-provider'

type Errors = Partial<Record<MyPinField, string>>

function focusFirstError(errors: Errors) {
  const field = (['current_password', 'pin'] as const).find(
    (name) => errors[name],
  )
  if (field) document.getElementById(`my-${field}`)?.focus()
}

/** Sets the PIN of `user`, the owner or admin who is logged in. Mount it only while open. */
export function SupervisorPinDialog({
  user,
  onClose,
  onSaved,
}: {
  user: User
  onClose: () => void
  onSaved: () => void
}) {
  const { mutate: checkError } = useOnError()
  const [password, setPassword] = useState('')
  const [pin, setPin] = useState('')
  const [showPin, setShowPin] = useState(false)
  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [isSaving, setIsSaving] = useState(false)

  const clearError = (field: MyPinField) => {
    setErrors((previous) => ({ ...previous, [field]: undefined }))
    setFormError(null)
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (isSaving) return
    const found: Errors = {}
    if (!password) found.current_password = 'Escribe tu contraseña.'
    const pinError = validateSupervisorPin(pin)
    if (pinError) found.pin = pinError
    setErrors(found)
    setFormError(null)
    if (Object.keys(found).length > 0) {
      focusFirstError(found)
      return
    }

    setIsSaving(true)
    try {
      await setMyPin({ current_password: password, pin })
      onSaved()
    } catch (err) {
      checkError(err)
      const mapped = mapMyPinError(err)
      setErrors(mapped.fields)
      setFormError(mapped.message)
      focusFirstError(mapped.fields)
    } finally {
      setIsSaving(false)
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !isSaving) onClose()
      }}
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-md">
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex min-w-0 flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>
              {user.has_pin ? 'Cambiar PIN de supervisor' : 'Crear PIN de supervisor'}
            </DialogTitle>
            <DialogDescription>
              Con este PIN autorizas operaciones en la caja sin cerrar la sesión
              del cajero.
            </DialogDescription>
          </DialogHeader>

          {/* Tells password managers whose password goes below. */}
          <input
            type="text"
            name="username"
            autoComplete="username"
            value={user.email ?? ''}
            readOnly
            hidden
          />

          <FieldGroup>
            <Field data-invalid={Boolean(errors.current_password) || undefined}>
              <FieldLabel htmlFor="my-current_password">
                Tu contraseña
              </FieldLabel>
              <Input
                id="my-current_password"
                name="current_password"
                type="password"
                required
                maxLength={256}
                value={password}
                autoComplete="current-password"
                enterKeyHint="next"
                onChange={(e) => {
                  setPassword(e.target.value)
                  clearError('current_password')
                }}
                aria-invalid={Boolean(errors.current_password)}
                aria-describedby={
                  errors.current_password
                    ? 'my-current_password-error'
                    : undefined
                }
              />
              {errors.current_password && (
                <FieldError id="my-current_password-error">
                  {errors.current_password}
                </FieldError>
              )}
            </Field>

            <Field data-invalid={Boolean(errors.pin) || undefined}>
              <FieldLabel htmlFor="my-pin">PIN nuevo</FieldLabel>
              <div className="relative">
                {/* Hidden with CSS, not type="password": browsers take a second
                    password input as the new password of the account and offer
                    to save the PIN over it. */}
                <Input
                  id="my-pin"
                  name="pin"
                  data-pin=""
                  required
                  value={pin}
                  inputMode="numeric"
                  maxLength={6}
                  autoComplete="off"
                  spellCheck={false}
                  enterKeyHint="done"
                  onChange={(e) => {
                    setPin(e.target.value)
                    clearError('pin')
                  }}
                  aria-invalid={Boolean(errors.pin)}
                  aria-describedby={
                    errors.pin ? 'my-pin-error my-pin-help' : 'my-pin-help'
                  }
                  className={cn(
                    'pr-9',
                    !showPin && '[-webkit-text-security:disc]',
                  )}
                />
                <button
                  type="button"
                  aria-pressed={showPin}
                  aria-label="Mostrar PIN"
                  onClick={() => setShowPin((previous) => !previous)}
                  className="absolute inset-y-0 right-0 flex w-9 items-center justify-center rounded-r-lg text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  {showPin ? (
                    <EyeOff className="size-4" aria-hidden="true" />
                  ) : (
                    <Eye className="size-4" aria-hidden="true" />
                  )}
                </button>
              </div>
              {errors.pin && (
                <FieldError id="my-pin-error">{errors.pin}</FieldError>
              )}
              <FieldDescription id="my-pin-help">
                6 números que no sean iguales ni seguidos. No se lo digas a nadie.
              </FieldDescription>
            </Field>
          </FieldGroup>

          {formError && <FieldError>{formError}</FieldError>}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={onClose}
              disabled={isSaving}
            >
              Cancelar
            </Button>
            <Button type="submit" disabled={isSaving}>
              {isSaving && <Spinner data-icon="inline-start" />}
              Guardar PIN
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
