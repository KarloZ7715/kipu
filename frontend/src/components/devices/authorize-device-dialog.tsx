import { useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
import { PaperNote } from '@/components/inventory/form-parts'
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
import { getCashRegisters } from '@/providers/cash-provider'
import {
  type CatalogHttpError,
  getCatalogErrorStatus,
} from '@/providers/data-provider'
import {
  authorizeDevice,
  type Device,
  getDeviceStatus,
} from '@/providers/device-provider'

const NO_REGISTER = 'none'

type Errors = { name?: string; register?: string; form?: string }

/** What a rejected authorization says, next to its field when it has one. */
function authorizeErrors(err: unknown): Errors {
  const location = (err as CatalogHttpError).problemErrors?.[0]?.location
  switch (getCatalogErrorStatus(err)) {
    case 401:
      return { form: 'Tu sesión expiró. Inicia sesión de nuevo.' }
    case 403:
      return { form: 'No tienes permiso para autorizar equipos.' }
    case 409:
      return location === 'body.name'
        ? { name: 'Ya tienes un equipo con ese nombre. Escribe otro.' }
        : { form: 'Este equipo ya está autorizado.' }
    case 422:
      if (location === 'body.cash_register_id') {
        return { register: 'Esa caja ya no está activa. Elige otra.' }
      }
      return { name: 'Escribe un nombre de 1 a 60 caracteres.' }
    default:
      return { form: 'No pudimos autorizar el equipo. Intenta de nuevo.' }
  }
}

/** Makes this browser a trusted device. Mount it only while open. */
export function AuthorizeDeviceDialog({
  devices,
  onClose,
  onAuthorized,
  onStale,
}: {
  /** Those of this business, to tell another one's authorization apart. */
  devices: Device[]
  onClose: () => void
  onAuthorized: (device: Device) => Promise<void>
  onStale: () => void
}) {
  const { mutate: checkError } = useOnError()
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [registerId, setRegisterId] = useState(NO_REGISTER)
  const [errors, setErrors] = useState<Errors>({})
  const [isSaving, setIsSaving] = useState(false)

  const registers = useQuery({
    queryKey: ['cash-registers'],
    queryFn: getCashRegisters,
    retry: false,
  })
  const browser = useQuery({
    queryKey: ['auth-device'],
    queryFn: getDeviceStatus,
    retry: false,
    gcTime: 0,
  })
  const trusted = browser.data?.device
  const isOtherBusiness =
    trusted != null && !devices.some((d) => d.id === trusted.id)

  const items = [
    { value: NO_REGISTER, label: 'Sin caja asociada' },
    ...(registers.data ?? [])
      .filter((r) => r.is_active)
      .map((r) => ({ value: r.id, label: `${r.code} · ${r.name}` })),
  ]

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    if (isSaving) return
    if (!name.trim()) {
      setErrors({ name: 'Escribe el nombre del equipo.' })
      document.getElementById('device-name')?.focus()
      return
    }
    setErrors({})
    setIsSaving(true)
    try {
      const device = await authorizeDevice(
        name.trim(),
        registerId === NO_REGISTER ? null : registerId,
      )
      await onAuthorized(device)
    } catch (err) {
      checkError(err)
      const found = authorizeErrors(err)
      setErrors(found)
      setIsSaving(false)
      if (found.register) {
        setRegisterId(NO_REGISTER)
        void queryClient.invalidateQueries({ queryKey: ['cash-registers'] })
      }
      if (getCatalogErrorStatus(err) === 409) onStale()
      if (found.name) document.getElementById('device-name')?.focus()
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
            <DialogTitle>Autorizar este equipo como caja</DialogTitle>
            <DialogDescription>
              Solo hazlo en un equipo del negocio.
            </DialogDescription>
          </DialogHeader>

          {isOtherBusiness && (
            <PaperNote>
              Este equipo está autorizado para otro negocio. Si continúas, sus
              cajeros ya no podrán entrar aquí con PIN.
            </PaperNote>
          )}

          <FieldGroup>
            <Field data-invalid={errors.name ? true : undefined}>
              <FieldLabel htmlFor="device-name">Nombre del equipo</FieldLabel>
              <Input
                id="device-name"
                autoFocus
                autoComplete="off"
                maxLength={60}
                placeholder="PC Mostrador 1"
                value={name}
                readOnly={isSaving}
                aria-invalid={errors.name ? true : undefined}
                aria-describedby={
                  errors.name ? 'device-name-error' : undefined
                }
                onChange={(e) => {
                  setName(e.target.value)
                  setErrors({})
                }}
                className="h-11"
              />
              {errors.name && (
                <FieldError id="device-name-error">{errors.name}</FieldError>
              )}
            </Field>

            <Field data-invalid={errors.register ? true : undefined}>
              <div className="flex items-center gap-2">
                <FieldLabel htmlFor="device-register">
                  Caja (opcional)
                </FieldLabel>
                <HelpNotePopover title="¿Para qué sirve?">
                  Preselecciona esta caja cuando un cajero entre por PIN.
                </HelpNotePopover>
              </div>
              <Select
                items={items}
                value={registerId}
                disabled={isSaving}
                onValueChange={(next) => {
                  if (!next) return
                  setRegisterId(next)
                  setErrors({})
                }}
              >
                <SelectTrigger id="device-register" className="h-11! w-full">
                  <SelectValue />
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
              {errors.register && <FieldError>{errors.register}</FieldError>}
            </Field>
          </FieldGroup>

          {errors.form && <FieldError>{errors.form}</FieldError>}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              className="h-11"
              disabled={isSaving}
              onClick={onClose}
            >
              Cancelar
            </Button>
            <Button type="submit" className="h-11" disabled={isSaving}>
              {isSaving && <Spinner data-icon="inline-start" />}
              Autorizar equipo
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
