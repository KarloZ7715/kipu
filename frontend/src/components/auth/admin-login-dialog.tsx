import { useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { dropRoleData, refreshIdentity } from '@/lib/session-queries'
import { signIn } from '@/providers/auth-provider'

/**
 * Signs in with email and password over the current session, keeping what is on
 * this device. Mount it only while open.
 */
export function AdminLoginDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    if (!email.trim() || !password) {
      setError('Ingresa tu correo y tu contraseña.')
      return
    }
    setPending(true)
    setError(null)
    const failure = await signIn({ email: email.trim(), password })
    if (failure) {
      setPending(false)
      setError(failure.message)
      return
    }
    await refreshIdentity(queryClient)
    onClose()
    void dropRoleData(queryClient)
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose()
      }}
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Entrar como administrador</DialogTitle>
          <DialogDescription>
            Lo que está en este equipo se conserva.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} noValidate className="flex flex-col gap-4">
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="admin-email">Correo electrónico</FieldLabel>
              <Input
                id="admin-email"
                name="email"
                type="email"
                autoComplete="username"
                spellCheck={false}
                autoFocus
                maxLength={254}
                value={email}
                disabled={pending}
                onChange={(e) => setEmail(e.target.value)}
                className="h-11"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="admin-password">Contraseña</FieldLabel>
              <Input
                id="admin-password"
                name="password"
                type="password"
                autoComplete="current-password"
                maxLength={256}
                value={password}
                disabled={pending}
                onChange={(e) => setPassword(e.target.value)}
                className="h-11"
              />
            </Field>
          </FieldGroup>
          {error && <FieldError>{error}</FieldError>}
          <Button type="submit" className="h-11" disabled={pending}>
            {pending && <Spinner data-icon="inline-start" />}
            Entrar
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
