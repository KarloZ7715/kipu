import { useLogin } from '@refinedev/core'
import { AlertCircle, Eye, EyeOff } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { PaperNote } from '@/components/inventory/form-parts'
import { Button } from '@/components/ui/button'
import { UNCONFIRMED_MOVEMENT_KEY } from '@/lib/cash'

type FieldErrors = {
  email?: string
  password?: string
}

const inputBaseClass =
  'flex h-9 w-full rounded-lg border border-input bg-transparent px-3 py-1 text-sm shadow-xs transition-colors placeholder:text-muted-foreground focus-visible:border-ring focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 user-invalid:border-destructive user-invalid:ring-destructive/20 aria-[invalid=true]:border-destructive aria-[invalid=true]:ring-destructive/20'

export function LoginPage() {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [serverError, setServerError] = useState<string | null>(null)

  const [unconfirmedCash] = useState(
    () => sessionStorage.getItem(UNCONFIRMED_MOVEMENT_KEY) !== null,
  )
  const { mutate: login, isPending } = useLogin<{
    email: string
    password: string
  }>()

  const syncFieldValidity = (el: HTMLInputElement) => {
    const name = el.name as keyof FieldErrors
    if (!el.validity.valid) {
      let message = 'Ingresa tu contraseña.'
      if (name === 'email') {
        message = el.validity.valueMissing
          ? 'Ingresa tu correo electrónico.'
          : 'Ingresa un correo electrónico válido (ejemplo: tu@negocio.co).'
      }
      setFieldErrors((prev) => ({ ...prev, [name]: message }))
    } else if (fieldErrors[name]) {
      setFieldErrors((prev) => ({ ...prev, [name]: undefined }))
    }
  }

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setServerError(null)

    const form = event.currentTarget
    if (!form.checkValidity()) {
      const firstInvalid = form.querySelector<HTMLInputElement>(':invalid')
      form
        .querySelectorAll<HTMLInputElement>('input')
        .forEach(syncFieldValidity)
      firstInvalid?.focus()
      return
    }

    sessionStorage.removeItem(UNCONFIRMED_MOVEMENT_KEY)
    login(
      { email: email.trim(), password },
      {
        onSuccess: (result) => {
          if (!result.success && result.error?.message) {
            setServerError(result.error.message)
          }
        },
        onError: (err) => {
          setServerError(
            err.message || 'No pudimos iniciar sesión. Intenta de nuevo.',
          )
        },
      },
    )
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-background p-4 text-foreground">
      <section className="w-full max-w-sm rounded-xl border border-border bg-card p-6 text-card-foreground shadow-xs">
        <header className="mb-6 space-y-1">
          <h1 className="text-xl font-semibold tracking-tight">Kipu</h1>
          <p className="text-sm text-muted-foreground">
            Inicia sesión con tu correo y contraseña.
          </p>
        </header>

        {unconfirmedCash && (
          <div className="mb-4">
            <PaperNote>
              No supimos si tu último movimiento de caja quedó registrado. Antes
              de anotarlo otra vez, pide a un administrador que revise el turno.
            </PaperNote>
          </div>
        )}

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

          <div className="space-y-1.5">
            <label
              htmlFor="email"
              className="block text-sm font-medium leading-none"
            >
              Correo electrónico
            </label>
            <input
              id="email"
              name="email"
              type="email"
              autoComplete="username"
              spellCheck={false}
              enterKeyHint="next"
              required
              maxLength={254}
              value={email}
              disabled={isPending}
              aria-invalid={fieldErrors.email ? 'true' : 'false'}
              aria-describedby={fieldErrors.email ? 'email-error' : undefined}
              onChange={(e) => {
                setEmail(e.target.value)
                if (fieldErrors.email) syncFieldValidity(e.target)
              }}
              onBlur={(e) => syncFieldValidity(e.target)}
              placeholder="tu@negocio.co"
              className={inputBaseClass}
            />
            {fieldErrors.email && (
              <p id="email-error" className="text-xs text-destructive">
                {fieldErrors.email}
              </p>
            )}
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="password"
              className="block text-sm font-medium leading-none"
            >
              Contraseña
            </label>
            <div className="relative">
              <input
                id="password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete="current-password"
                enterKeyHint="done"
                required
                maxLength={256}
                value={password}
                disabled={isPending}
                aria-invalid={fieldErrors.password ? 'true' : 'false'}
                aria-describedby={
                  fieldErrors.password ? 'password-error' : undefined
                }
                onChange={(e) => {
                  setPassword(e.target.value)
                  if (fieldErrors.password) syncFieldValidity(e.target)
                }}
                onBlur={(e) => syncFieldValidity(e.target)}
                className={`${inputBaseClass} pr-9`}
              />
              <button
                type="button"
                aria-pressed={showPassword}
                aria-label="Mostrar contraseña"
                disabled={isPending}
                onClick={() => setShowPassword((prev) => !prev)}
                className="absolute inset-y-0 right-0 flex w-9 items-center justify-center rounded-r-lg text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                {showPassword ? (
                  <EyeOff className="size-4" aria-hidden="true" />
                ) : (
                  <Eye className="size-4" aria-hidden="true" />
                )}
              </button>
            </div>
            {fieldErrors.password && (
              <p id="password-error" className="text-xs text-destructive">
                {fieldErrors.password}
              </p>
            )}
          </div>

          <Button type="submit" className="w-full" disabled={isPending}>
            {isPending ? 'Iniciando sesión...' : 'Iniciar sesión'}
          </Button>
        </form>
      </section>
    </main>
  )
}
