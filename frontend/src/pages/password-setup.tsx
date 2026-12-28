import { AlertCircle, Eye, EyeOff } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Link, useLocation } from 'react-router'
import { apiClient } from '@/api/client'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { authProvider } from '@/providers/auth-provider'

const MIN_PASSWORD_LENGTH = 10

type FieldErrors = { email?: string; password?: string }

function validate(form: HTMLFormElement, password: string): FieldErrors {
  const email = form.elements.namedItem('email') as HTMLInputElement
  const errors: FieldErrors = {}
  if (email.validity.valueMissing) {
    errors.email = 'Ingresa tu correo electrónico.'
  } else if (!email.validity.valid) {
    errors.email =
      'Ingresa un correo electrónico válido (ejemplo: tu@negocio.co).'
  }
  // The API counts characters, not UTF-16 units.
  if ([...password].length < MIN_PASSWORD_LENGTH) {
    errors.password = `Usa al menos ${MIN_PASSWORD_LENGTH} caracteres.`
  }
  return errors
}

/** Lets a new user choose their password with the one-time link they received. */
export function PasswordSetupPage() {
  // The token travels in the fragment, so it never reaches a server log.
  const token = useLocation().hash.slice(1)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [serverError, setServerError] = useState<string | null>(null)
  const [isSaving, setIsSaving] = useState(false)
  const [isDone, setIsDone] = useState(false)

  const save = async () => {
    const credentials = { email: email.trim(), password }
    const { response } = await apiClient.POST('/auth/password-setup', {
      body: { ...credentials, token },
    })
    if (response.status === 403) {
      setServerError(
        'El enlace ya se usó, venció o no corresponde a este correo. Revisa el correo o pide un enlace nuevo a quien te lo envió.',
      )
      return
    }
    if (!response.ok) {
      setServerError(
        response.status === 422
          ? 'Revisa el correo y la contraseña.'
          : 'No pudimos guardar tu contraseña. Intenta de nuevo.',
      )
      return
    }

    const { success } = await authProvider.login(credentials)
    if (success) {
      // A full load also drops data cached by a previous session.
      window.location.replace('/')
      return
    }
    setIsDone(true)
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = event.currentTarget
    const found = validate(form, password)
    setErrors(found)
    setServerError(null)
    const firstInvalid = found.email ? 'email' : found.password && 'password'
    if (firstInvalid) {
      ;(form.elements.namedItem(firstInvalid) as HTMLInputElement).focus()
      return
    }

    setIsSaving(true)
    try {
      await save()
    } catch {
      setServerError('No pudimos conectar con el servidor. Intenta de nuevo.')
    } finally {
      setIsSaving(false)
    }
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-background p-4 text-foreground">
      <section className="w-full max-w-sm rounded-xl border border-border bg-card p-6 text-card-foreground shadow-xs">
        <header className="mb-6 space-y-1">
          <h1 className="text-xl font-semibold tracking-tight">
            Crea tu contraseña
          </h1>
          {token && !isDone && (
            <p className="text-sm text-muted-foreground">
              Con ella entrarás a Kipu. Solo tú la conoces.
            </p>
          )}
        </header>

        {!token ? (
          <p className="text-sm">
            El enlace está incompleto. Ábrelo de nuevo desde el mensaje que
            recibiste, sin recortarlo.
          </p>
        ) : isDone ? (
          <p role="status" className="text-sm">
            Tu contraseña quedó guardada.{' '}
            <Link to="/login" className="font-medium underline">
              Inicia sesión
            </Link>{' '}
            para entrar.
          </p>
        ) : (
          <form onSubmit={handleSubmit} noValidate className="space-y-4">
            {serverError && (
              <div
                role="alert"
                className="flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
              >
                <AlertCircle
                  className="mt-0.5 size-4 shrink-0"
                  aria-hidden="true"
                />
                <span>{serverError}</span>
              </div>
            )}

            <Field data-invalid={!!errors.email}>
              <FieldLabel htmlFor="email">Correo electrónico</FieldLabel>
              <Input
                id="email"
                name="email"
                type="email"
                autoComplete="username"
                spellCheck={false}
                required
                maxLength={254}
                value={email}
                disabled={isSaving}
                aria-invalid={!!errors.email}
                aria-describedby={errors.email ? 'email-error' : 'email-help'}
                onChange={(e) => {
                  setEmail(e.target.value)
                  setErrors((prev) => ({ ...prev, email: undefined }))
                }}
                placeholder="tu@negocio.co"
              />
              {errors.email ? (
                <FieldError id="email-error">{errors.email}</FieldError>
              ) : (
                <FieldDescription id="email-help">
                  El que registraron para ti en Kipu.
                </FieldDescription>
              )}
            </Field>

            <Field data-invalid={!!errors.password}>
              <FieldLabel htmlFor="password">Contraseña nueva</FieldLabel>
              <div className="relative">
                <Input
                  id="password"
                  name="password"
                  type={showPassword ? 'text' : 'password'}
                  autoComplete="new-password"
                  required
                  maxLength={256}
                  value={password}
                  disabled={isSaving}
                  aria-invalid={!!errors.password}
                  aria-describedby={
                    errors.password ? 'password-error' : 'password-help'
                  }
                  onChange={(e) => {
                    setPassword(e.target.value)
                    setErrors((prev) => ({ ...prev, password: undefined }))
                  }}
                  className="pr-9"
                />
                <button
                  type="button"
                  aria-pressed={showPassword}
                  aria-label="Mostrar contraseña"
                  disabled={isSaving}
                  onClick={() => setShowPassword((prev) => !prev)}
                  className="absolute inset-y-0 right-0 flex w-9 items-center justify-center rounded-r-lg text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  {showPassword ? (
                    <EyeOff className="size-4" aria-hidden="true" />
                  ) : (
                    <Eye className="size-4" aria-hidden="true" />
                  )}
                </button>
              </div>
              {errors.password ? (
                <FieldError id="password-error">{errors.password}</FieldError>
              ) : (
                <FieldDescription id="password-help">
                  Mínimo {MIN_PASSWORD_LENGTH} caracteres.
                </FieldDescription>
              )}
            </Field>

            <Button type="submit" className="w-full" disabled={isSaving}>
              {isSaving ? 'Guardando...' : 'Guardar y entrar'}
            </Button>
          </form>
        )}
      </section>
    </main>
  )
}
