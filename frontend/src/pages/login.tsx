import { useLogin } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertCircle, Eye, EyeOff } from 'lucide-react'
import { type FormEvent, type ReactNode, useState } from 'react'
import { DevicePinCard } from '@/components/auth/device-pin-card'
import { PaperNote } from '@/components/inventory/form-parts'
import { LoadError } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { UNCONFIRMED_MOVEMENT_KEY } from '@/lib/cash'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import { getDeviceStatus } from '@/providers/device-provider'

type FieldErrors = {
  email?: string
  password?: string
}

const inputBaseClass =
  'flex h-9 w-full rounded-lg border border-input bg-transparent px-3 py-1 text-sm shadow-xs transition-colors placeholder:text-muted-foreground focus-visible:border-ring focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 user-invalid:border-destructive user-invalid:ring-destructive/20 aria-[invalid=true]:border-destructive aria-[invalid=true]:ring-destructive/20'

const DEVICE_NOTES = {
  revoked:
    'Este equipo ya no está autorizado como caja. Entra para autorizarlo de nuevo.',
  expired:
    'La autorización de este equipo venció por falta de uso. Entra para autorizarlo de nuevo.',
}

/**
 * The PIN screen on a trusted device, and the email and password form anywhere
 * else.
 */
export function LoginPage() {
  const [withPassword, setWithPassword] = useState(false)
  const [unconfirmedCash] = useState(
    () => sessionStorage.getItem(UNCONFIRMED_MOVEMENT_KEY) !== null,
  )
  const { data, error, isPending, refetch } = useQuery({
    queryKey: ['auth-device'],
    queryFn: getDeviceStatus,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  })

  const notice = unconfirmedCash && (
    <PaperNote>
      No supimos si tu último movimiento de caja quedó registrado. Antes de
      anotarlo otra vez, pide a un administrador que revise el turno.
    </PaperNote>
  )
  const passwordLink = (
    <Button
      variant="link"
      className="h-11 self-center text-muted-foreground"
      onClick={() => setWithPassword(true)}
    >
      Entrar con correo y contraseña
    </Button>
  )
  const suspended = getCatalogErrorStatus(error) === 403

  if (!withPassword && !data && !suspended) {
    // Until the answer arrives, the email form could be the wrong one.
    if (isPending) return <LoadingCard />
    return (
      <Page>
        <LoadError
          title="No pudimos revisar este equipo"
          onRetry={() => void refetch()}
        />
        {passwordLink}
      </Page>
    )
  }

  const device = data?.status === 'authorized' ? data.device : null
  if (device && !withPassword) {
    return (
      <Page>
        <DevicePinCard
          device={device}
          notice={notice}
          onDeviceRejected={async () => {
            await refetch()
          }}
          passwordLink={passwordLink}
        />
      </Page>
    )
  }

  return (
    <PasswordCard
      notice={
        <>
          {(data?.status === 'revoked' || data?.status === 'expired') && (
            <PaperNote>{DEVICE_NOTES[data.status]}</PaperNote>
          )}
          {suspended && (
            <PaperNote>
              Esta cuenta está suspendida. Contacta a soporte.
            </PaperNote>
          )}
          {notice}
        </>
      }
      footer={
        device && (
          <Button
            variant="link"
            className="mt-2 h-11 w-full text-muted-foreground"
            onClick={() => setWithPassword(false)}
          >
            Volver a entrar con PIN
          </Button>
        )
      }
    />
  )
}

function Page({ children }: { children: ReactNode }) {
  return (
    <main className="flex min-h-dvh items-center justify-center bg-background p-4 text-foreground">
      <section className="flex w-full max-w-[440px] flex-col gap-4 rounded-xl border border-border bg-card p-5 text-card-foreground shadow-xs sm:p-6">
        {children}
      </section>
    </main>
  )
}

function LoadingCard() {
  return (
    <Page>
      <div role="status" aria-busy="true" className="flex flex-col gap-4">
        <span className="sr-only">Cargando</span>
        <Skeleton className="mx-auto size-11 rounded-full" />
        <Skeleton className="mx-auto h-6 w-3/5" />
        <Skeleton className="h-11 w-full" />
        <Skeleton className="h-40 w-full" />
      </div>
    </Page>
  )
}

function PasswordCard({
  notice,
  footer,
}: {
  notice: ReactNode
  footer: ReactNode
}) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [serverError, setServerError] = useState<string | null>(null)
  const { mutate: login, isPending } = useLogin<{
    email: string
    password: string
  }>()
  const queryClient = useQueryClient()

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
    // A 401 cached from the last session would end this one as it opens.
    queryClient.removeQueries({
      predicate: ({ queryKey }) =>
        queryKey[0] !== 'auth' && queryKey[0] !== 'auth-device',
    })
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

        <div className="mb-4 flex flex-col gap-2 empty:hidden">{notice}</div>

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
        {footer}
      </section>
    </main>
  )
}
