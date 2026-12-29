import { useGetIdentity, useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { LoadError, RestrictedAccess } from '@/components/state-blocks'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import {
  formatCop,
  formatDecimalInput,
  normalizeRateString,
  parseRateToBps,
} from '@/lib/money'
import type { Principal } from '@/providers/auth-provider'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  getCashierDiscountLimit,
  setCashierDiscountLimit,
} from '@/providers/discount-provider'

const EXAMPLE_CENTS = 1_000_000

/** What the limit means, with a product of $ 10.000. */
function describeLimit(bps: bigint): string {
  if (bps === 0n) {
    return 'Un cajero necesita el PIN de un supervisor para cualquier descuento.'
  }
  if (bps === 10_000n) {
    return 'Un cajero puede dar cualquier descuento sin pedir permiso, incluso regalar un producto.'
  }
  const discount = Number((BigInt(EXAMPLE_CENTS) * bps) / 10_000n)
  return `En un producto de ${formatCop(EXAMPLE_CENTS)}, un cajero puede descontar hasta ${formatCop(discount)} sin pedir permiso.`
}

function LimitForm({
  saved,
  onSaved,
}: {
  saved: string
  onSaved: (limit: string) => void
}) {
  const { mutate: checkError } = useOnError()
  const [value, setValue] = useState(() => formatDecimalInput(saved))
  const [submitted, setSubmitted] = useState(false)
  const [pending, setPending] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const bps = parseRateToBps(value)
  const isInvalid = submitted && bps === null

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending) return
    setSubmitted(true)
    setFormError(null)
    const percent = normalizeRateString(value)
    if (percent === null) {
      inputRef.current?.focus()
      return
    }
    setPending(true)
    try {
      onSaved(await setCashierDiscountLimit(percent))
    } catch (err) {
      checkError(err)
      setFormError(
        getCatalogErrorStatus(err) === 403
          ? 'No tienes permiso para cambiar el tope.'
          : 'No pudimos guardar el tope. Intenta de nuevo.',
      )
    } finally {
      setPending(false)
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      noValidate
      className="flex flex-col gap-4 rounded-xl border border-border bg-card p-5 shadow-2xs"
    >
      <Field data-invalid={isInvalid || undefined}>
        <FieldLabel htmlFor="discount-limit">
          Descuento máximo sin permiso
        </FieldLabel>
        <div className="relative max-w-40">
          <Input
            id="discount-limit"
            ref={inputRef}
            inputMode="decimal"
            autoComplete="off"
            maxLength={6}
            value={value}
            disabled={pending}
            aria-invalid={isInvalid}
            aria-describedby={
              isInvalid ? 'discount-limit-error' : 'discount-limit-help'
            }
            onChange={(e) => setValue(e.target.value)}
            className="h-10 bg-card pr-8 tabular-nums"
          />
          <span
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm text-muted-foreground"
          >
            %
          </span>
        </div>
        {isInvalid ? (
          <FieldError id="discount-limit-error">
            Escribe un número de 0 a 100, con máximo 2 decimales.
          </FieldError>
        ) : (
          <FieldDescription id="discount-limit-help">
            {bps === null ? 'Escribe un número de 0 a 100.' : describeLimit(bps)}
          </FieldDescription>
        )}
      </Field>
      <p className="text-sm text-muted-foreground">
        Se revisa en cada producto de la venta. Propietarios y administradores
        no tienen tope.
      </p>
      {formError && <FieldError>{formError}</FieldError>}
      <Button type="submit" className="self-start" disabled={pending}>
        {pending && <Spinner data-icon="inline-start" />}
        Guardar
      </Button>
    </form>
  )
}

export function DiscountsPage() {
  const { data: user } = useGetIdentity<Principal>()
  const canView = user?.role === 'owner' || user?.role === 'admin'
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const queryClient = useQueryClient()
  const queryKey = ['discount-policy']
  const { data, error, isError, refetch } = useQuery({
    queryKey,
    queryFn: getCashierDiscountLimit,
    // A null identity means the session expired: the request then fails with
    // 401 and leads to the login page instead of loading forever.
    enabled: canView || user === null,
    retry: false,
  })

  useEffect(() => {
    if (error) checkError(error)
  }, [error, checkError])
  useEffect(() => {
    document.title = 'Descuentos · Kipu'
  }, [])

  if (user && !canView) {
    return (
      <RestrictedAccess title="Sin acceso a los descuentos">
        Solo el propietario y los administradores pueden cambiar el tope de
        descuento.
      </RestrictedAccess>
    )
  }

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-5 py-6">
      <div>
        <h1 className="text-xl font-extrabold tracking-tight">Descuentos</h1>
        <p className="text-sm text-muted-foreground">
          Cuánto puede rebajar un cajero sin llamar a un supervisor.
        </p>
      </div>
      {isError && data === undefined ? (
        <LoadError
          title="No pudimos cargar el tope"
          onRetry={() => void refetch()}
        />
      ) : data === undefined ? (
        <Skeleton className="h-56 w-full rounded-xl" aria-busy="true" />
      ) : (
        <LimitForm
          // Another person may have changed it.
          key={data}
          saved={data}
          onSaved={(limit) => {
            // A refetch in progress would bring the old limit back.
            void queryClient.cancelQueries({ queryKey })
            queryClient.setQueryData(queryKey, limit)
            showSuccess('Tope de descuento guardado')
          }}
        />
      )}
    </div>
  )
}
