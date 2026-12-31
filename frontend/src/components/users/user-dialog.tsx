import { useOnError } from '@refinedev/core'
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
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { ROLE_LABELS, type Role } from '@/lib/roles'
import {
  type User,
  type UserAccess,
  type UserField,
  createUser,
  mapUserError,
  updateUser,
} from '@/providers/users-provider'

type Errors = Partial<Record<UserField, string>>

const ROLE_HELP: Record<Role, string> = {
  cashier: 'Vende en la caja. Entra con un PIN.',
  warehouse: 'Recibe compras y consulta el catálogo.',
  admin: 'Maneja el catálogo, las cajas y los usuarios.',
  owner: 'Puede hacer todo, incluido el perfil fiscal.',
}

// In form order, so submitting focuses the first field with an error.
const FIELD_ORDER: UserField[] = ['full_name', 'role', 'email', 'pin']

function focusFirstError(errors: Errors) {
  const field = FIELD_ORDER.find((name) => errors[name])
  if (field) document.getElementById(`user-${field}`)?.focus()
}

/** Creates a user, or changes `user`. Mount it only while open. */
export function UserDialog({
  user,
  canManageOwners,
  onClose,
  onSaved,
}: {
  user: User | null
  canManageOwners: boolean
  onClose: () => void
  onSaved: (user: User, access: UserAccess | null) => void
}) {
  const { mutate: checkError } = useOnError()
  const [fullName, setFullName] = useState(user?.full_name ?? '')
  const [role, setRole] = useState<Role>(user?.role ?? 'cashier')
  const [email, setEmail] = useState('')
  const [pin, setPin] = useState('')
  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [isSaving, setIsSaving] = useState(false)

  const roles = (['cashier', 'warehouse', 'admin', 'owner'] as const)
    .filter((value) => value !== 'owner' || canManageOwners)
    .map((value) => ({ value, label: ROLE_LABELS[value] }))
  const isCashier = role === 'cashier'
  const needsPin = isCashier && user?.role !== 'cashier'
  const needsEmail = !isCashier && !user?.email

  const clearError = (field: UserField) => {
    setErrors((previous) => ({ ...previous, [field]: undefined }))
    setFormError(null)
  }

  const validate = (form: HTMLFormElement): Errors => {
    const found: Errors = {}
    if (!fullName.trim()) found.full_name = 'Escribe el nombre.'
    if (needsEmail) {
      const input = form.elements.namedItem('email') as HTMLInputElement
      if (!input.validity.valid) {
        found.email = 'Ingresa un correo electrónico válido.'
      }
    }
    if (isCashier && (needsPin || pin) && !/^[0-9]{4,6}$/.test(pin)) {
      found.pin = 'El PIN debe tener de 4 a 6 números.'
    }
    return found
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (isSaving) return
    const found = validate(event.currentTarget)
    setErrors(found)
    setFormError(null)
    if (Object.keys(found).length > 0) {
      focusFirstError(found)
      return
    }

    const name = fullName.trim()
    const access = {
      ...(needsEmail && { email: email.trim() }),
      ...(isCashier && pin && { pin }),
    }
    setIsSaving(true)
    try {
      // Only what changed is sent, so it cannot undo someone else's change.
      const saved = user
        ? await updateUser(user.id, {
            ...(name !== user.full_name && { full_name: name }),
            ...(role !== user.role && { role }),
            ...access,
          })
        : await createUser({ full_name: name, role, ...access })
      onSaved(saved.user, saved.access)
    } catch (err) {
      checkError(err)
      const mapped = mapUserError(err)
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
              {user ? 'Editar usuario' : 'Agregar usuario'}
            </DialogTitle>
            <DialogDescription>
              Cada persona debe tener su propio usuario, para saber quién hizo
              cada venta y movimiento.
            </DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field data-invalid={Boolean(errors.full_name) || undefined}>
              <FieldLabel htmlFor="user-full_name">Nombre</FieldLabel>
              <Input
                id="user-full_name"
                value={fullName}
                maxLength={120}
                autoComplete="off"
                onChange={(e) => {
                  setFullName(e.target.value)
                  clearError('full_name')
                }}
                aria-invalid={Boolean(errors.full_name)}
                aria-describedby={
                  errors.full_name ? 'user-full_name-error' : undefined
                }
              />
              {errors.full_name && (
                <FieldError id="user-full_name-error">
                  {errors.full_name}
                </FieldError>
              )}
            </Field>

            <Field data-invalid={Boolean(errors.role) || undefined}>
              <FieldLabel htmlFor="user-role">Rol</FieldLabel>
              <Select
                items={roles}
                value={role}
                onValueChange={(next) => {
                  if (!next) return
                  setRole(next)
                  setErrors({})
                  setFormError(null)
                }}
              >
                <SelectTrigger
                  id="user-role"
                  className="w-full"
                  aria-invalid={Boolean(errors.role)}
                  aria-describedby="user-role-help"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  <SelectGroup>
                    {roles.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
              {errors.role && <FieldError>{errors.role}</FieldError>}
              <FieldDescription id="user-role-help">
                {ROLE_HELP[role]}
              </FieldDescription>
            </Field>

            {needsEmail && (
              <Field data-invalid={Boolean(errors.email) || undefined}>
                <FieldLabel htmlFor="user-email">Correo electrónico</FieldLabel>
                <Input
                  id="user-email"
                  name="email"
                  type="email"
                  required
                  maxLength={254}
                  value={email}
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(e) => {
                    setEmail(e.target.value)
                    clearError('email')
                  }}
                  aria-invalid={Boolean(errors.email)}
                  aria-describedby={
                    errors.email
                      ? 'user-email-error user-email-help'
                      : 'user-email-help'
                  }
                />
                {errors.email && (
                  <FieldError id="user-email-error">{errors.email}</FieldError>
                )}
                <FieldDescription id="user-email-help">
                  Revísalo bien: después no se puede cambiar. Al guardar te damos
                  un enlace para que cree su contraseña.
                </FieldDescription>
              </Field>
            )}

            {isCashier && (
              <Field data-invalid={Boolean(errors.pin) || undefined}>
                <FieldLabel htmlFor="user-pin">
                  {needsPin ? 'PIN' : 'PIN nuevo (opcional)'}
                </FieldLabel>
                <Input
                  id="user-pin"
                  data-pin=""
                  value={pin}
                  inputMode="numeric"
                  maxLength={6}
                  autoComplete="off"
                  onChange={(e) => {
                    setPin(e.target.value)
                    clearError('pin')
                  }}
                  aria-invalid={Boolean(errors.pin)}
                  aria-describedby={
                    errors.pin
                      ? 'user-pin-error user-pin-help'
                      : 'user-pin-help'
                  }
                />
                {errors.pin && (
                  <FieldError id="user-pin-error">{errors.pin}</FieldError>
                )}
                <FieldDescription id="user-pin-help">
                  De 4 a 6 números.{' '}
                  {needsPin
                    ? 'Díselo solo a esta persona.'
                    : user?.has_pin
                      ? 'Déjalo vacío para conservar el actual.'
                      : 'Déjalo vacío si solo entra con su correo.'}
                </FieldDescription>
              </Field>
            )}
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
              Guardar
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
