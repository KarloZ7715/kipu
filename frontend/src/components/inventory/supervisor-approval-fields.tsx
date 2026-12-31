import { useQuery } from '@tanstack/react-query'
import { EyeIcon, EyeOffIcon } from 'lucide-react'
import { type Ref, useId, useState } from 'react'
import { Link } from 'react-router'
import { PaperNote } from '@/components/inventory/form-parts'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import type { Approval } from '@/lib/approval'
import type { Role } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { getSupervisors } from '@/providers/users-provider'

/** Supervisor picker and PIN for an operation an owner or admin must approve. */
export function SupervisorApprovalFields({
  role,
  value,
  onChange,
  errors,
  pinRef,
}: {
  role: Role
  value: Approval
  onChange: (value: Approval) => void
  errors: Partial<Record<keyof Approval, string>>
  pinRef?: Ref<HTMLInputElement>
}) {
  const id = useId()
  const [showPin, setShowPin] = useState(false)
  const { data, isError, refetch } = useQuery({
    queryKey: ['supervisors'],
    queryFn: getSupervisors,
    staleTime: 0,
    retry: false,
  })

  if (isError && !data) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        <p>No pudimos cargar quién puede aprobar.</p>
        <Button type="button" variant="outline" onClick={() => refetch()}>
          Reintentar
        </Button>
      </div>
    )
  }
  if (!data) return <Skeleton className="h-16 w-full" />
  if (data.length === 0) {
    return (
      <PaperNote>
        Ningún supervisor tiene PIN.{' '}
        {role !== 'owner' && role !== 'admin' ? (
          'Pide al propietario o administrador que lo cree en Negocio, Usuarios.'
        ) : (
          <Link
            to="/negocio/usuarios"
            className="font-semibold text-monte underline underline-offset-4"
          >
            Crear el PIN en Usuarios
          </Link>
        )}
      </PaperNote>
    )
  }

  const items = data.map((s) => ({ value: s.user_id, label: s.full_name }))

  return (
    <div className="grid grid-cols-1 items-start gap-3 sm:grid-cols-2">
      <Field data-invalid={errors.userId ? true : undefined}>
        <FieldLabel htmlFor={`${id}-user`}>Aprueba</FieldLabel>
        <Select
          items={items}
          value={value.userId || null}
          onValueChange={(userId) =>
            onChange({ userId: userId ?? '', pin: '' })
          }
        >
          <SelectTrigger
            id={`${id}-user`}
            aria-invalid={errors.userId ? true : undefined}
            className="h-10! w-full bg-card"
          >
            <SelectValue placeholder="Elige supervisor" />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {items.map((item) => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
        {errors.userId && <FieldError>{errors.userId}</FieldError>}
      </Field>
      <Field data-invalid={errors.pin ? true : undefined}>
        <FieldLabel htmlFor={`${id}-pin`}>PIN de supervisor</FieldLabel>
        <div className="relative">
          {/* Masked with CSS: browsers offer to save type="password". */}
          <Input
            id={`${id}-pin`}
            ref={pinRef}
            name="supervisor_pin"
            data-pin=""
            inputMode="numeric"
            maxLength={6}
            autoComplete="off"
            spellCheck={false}
            value={value.pin}
            aria-invalid={errors.pin ? true : undefined}
            aria-describedby={errors.pin ? `${id}-pin-error` : undefined}
            onChange={(e) =>
              onChange({ ...value, pin: e.target.value.replace(/\D/g, '') })
            }
            className={cn(
              'h-10 bg-card pr-11 tabular-nums',
              !showPin && '[-webkit-text-security:disc]',
            )}
          />
          <button
            type="button"
            aria-pressed={showPin}
            aria-label="Mostrar PIN"
            onClick={() => setShowPin((previous) => !previous)}
            className="absolute inset-y-0 right-0 flex w-10 items-center justify-center rounded-r-lg text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            {showPin ? (
              <EyeOffIcon className="size-4" aria-hidden="true" />
            ) : (
              <EyeIcon className="size-4" aria-hidden="true" />
            )}
          </button>
        </div>
        {errors.pin && (
          <FieldError id={`${id}-pin-error`}>{errors.pin}</FieldError>
        )}
      </Field>
    </div>
  )
}
