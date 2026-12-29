import { useOnError } from '@refinedev/core'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useEffect, useRef, useState } from 'react'
import { HelpNotePopover } from '@/components/brand/help-note-popover'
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
import { Skeleton } from '@/components/ui/skeleton'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { formatNit, hasWrongCheckDigit, normalizeNit } from '@/lib/purchase-draft'
import { getCatalogErrorStatus } from '@/providers/data-provider'
import {
  createSupplier,
  fieldProblems,
  getSupplier,
  type Supplier,
  updateSupplier,
} from '@/providers/purchasing-provider'

export type SupplierDialogState =
  | { open: false }
  | { open: true; supplierId: string | null; initialName?: string }

export function SupplierFormDialog({
  state,
  readOnly = false,
  onClose,
  onSaved,
}: {
  state: SupplierDialogState
  readOnly?: boolean
  onClose: () => void
  onSaved?: (supplier: Supplier) => void
}) {
  return (
    <Dialog
      open={state.open}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto overscroll-contain sm:max-w-lg">
        {state.open && (
          <SupplierDialogBody
            key={state.supplierId ?? 'new'}
            supplierId={state.supplierId}
            initialName={state.initialName}
            readOnly={readOnly}
            onClose={onClose}
            onSaved={onSaved}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

type BodyProps = {
  supplierId: string | null
  initialName?: string
  readOnly: boolean
  onClose: () => void
  onSaved?: (supplier: Supplier) => void
}

function SupplierDialogBody(props: BodyProps) {
  const { supplierId, readOnly } = props
  // PUT replaces the whole record, so editing starts from a fresh read.
  const { data, isError, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['supplier', supplierId],
    queryFn: () => getSupplier(supplierId!),
    enabled: supplierId !== null,
    staleTime: 0,
    gcTime: 0,
    placeholderData: undefined,
    retry: false,
  })

  const title = !supplierId
    ? 'Nuevo proveedor'
    : readOnly
      ? 'Proveedor'
      : 'Editar proveedor'

  return (
    <>
      <DialogHeader>
        <DialogTitle className="text-lg font-extrabold">{title}</DialogTitle>
        <DialogDescription className="sr-only">
          Datos de contacto del proveedor
        </DialogDescription>
      </DialogHeader>
      {supplierId === null ? (
        <SupplierForm {...props} />
      ) : isError ? (
        <div role="alert" className="flex flex-col items-start gap-3">
          <p>No pudimos cargar el proveedor.</p>
          <Button variant="outline" size="lg" onClick={() => refetch()}>
            Reintentar
          </Button>
        </div>
      ) : data && isFetchedAfterMount ? (
        <SupplierForm {...props} supplier={data} />
      ) : (
        <div className="flex flex-col gap-3" aria-busy="true">
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-9 w-full" />
        </div>
      )}
    </>
  )
}

const FIELDS = [
  { name: 'contact_name', label: 'Contacto', max: 120, type: 'text' },
  { name: 'phone', label: 'Teléfono', max: 120, type: 'tel' },
  { name: 'email', label: 'Correo', max: 120, type: 'email' },
  { name: 'address', label: 'Dirección', max: 240, type: 'text' },
] as const

function SupplierForm({
  supplier,
  initialName,
  readOnly,
  onClose,
  onSaved,
}: BodyProps & { supplier?: Supplier }) {
  const queryClient = useQueryClient()
  const { mutate: checkError } = useOnError()
  const { showSuccess, showError } = useKipuToast()
  const [initial] = useState(() => ({
    name: supplier?.name ?? initialName ?? '',
    nit: supplier?.nit ? formatNit(supplier.nit) : '',
    contact_name: supplier?.contact_name ?? '',
    phone: supplier?.phone ?? '',
    email: supplier?.email ?? '',
    address: supplier?.address ?? '',
  }))
  const [values, setValues] = useState(initial)
  const dirty = (Object.keys(initial) as (keyof typeof initial)[]).some(
    (name) => values[name] !== initial[name],
  )
  const [errors, setErrors] = useState<{ name?: string; nit?: string }>({})
  const [confirmingOff, setConfirmingOff] = useState(false)
  const [busy, setBusy] = useState(false)
  const busyRef = useRef(false)
  const confirmTitleRef = useRef<HTMLParagraphElement>(null)
  const toggleRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (confirmingOff) confirmTitleRef.current?.focus()
  }, [confirmingOff])

  const set = (name: keyof typeof values, value: string) => {
    setValues((prev) => ({ ...prev, [name]: value }))
    if (name === 'name' || name === 'nit') {
      setErrors((prev) => ({ ...prev, [name]: undefined }))
    }
  }

  const showFieldError = (field: 'name' | 'nit', message: string) => {
    setErrors({ [field]: message })
    document.getElementById(`supplier-${field}`)?.focus()
  }

  const run = async (save: () => Promise<Supplier>, done: string) => {
    if (busyRef.current) return
    busyRef.current = true
    setBusy(true)
    try {
      const saved = await save()
      void queryClient.invalidateQueries({ queryKey: ['suppliers'] })
      showSuccess(done)
      onSaved?.(saved)
      onClose()
    } catch (err) {
      const status = getCatalogErrorStatus(err)
      const locations = fieldProblems(err).map((p) => p.location)
      if (status === 401) checkError(err)
      if (status === 409 && locations.includes('body.name')) {
        showFieldError('name', 'Ya tienes un proveedor con ese nombre.')
      } else if (status === 409 && locations.includes('body.nit')) {
        showFieldError('nit', 'Otro proveedor ya usa este NIT.')
      } else {
        showError('No pudimos guardar el proveedor. Intenta de nuevo.')
      }
    } finally {
      busyRef.current = false
      setBusy(false)
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    event.stopPropagation()
    const name = values.name.trim()
    if (!name) {
      showFieldError('name', 'Escribe el nombre del proveedor.')
      return
    }
    const nit = normalizeNit(values.nit)
    const body = {
      name,
      ...(nit ? { nit } : {}),
      ...Object.fromEntries(
        FIELDS.map((f) => [f.name, values[f.name].trim()]).filter(([, v]) => v),
      ),
    }
    void run(
      () =>
        supplier
          ? updateSupplier(supplier.id, {
              ...body,
              is_active: supplier.is_active,
            })
          : createSupplier(body),
      supplier ? 'Proveedor guardado' : 'Proveedor creado',
    )
  }

  /** Changes only the status, on top of whatever is stored right now. */
  const setActive = (id: string, isActive: boolean) =>
    run(
      async () => {
        const fresh = await getSupplier(id)
        return updateSupplier(id, {
          name: fresh.name,
          nit: fresh.nit,
          contact_name: fresh.contact_name,
          phone: fresh.phone,
          email: fresh.email,
          address: fresh.address,
          is_active: isActive,
        })
      },
      isActive ? 'Proveedor reactivado' : 'Proveedor desactivado',
    )

  return (
    <form noValidate onSubmit={handleSubmit} className="flex flex-col gap-4">
      <FieldGroup>
        <Field data-invalid={Boolean(errors.name) || undefined}>
          <FieldLabel htmlFor="supplier-name">Nombre</FieldLabel>
          <Input
            id="supplier-name"
            name="name"
            value={values.name}
            onChange={(e) => set('name', e.target.value)}
            aria-invalid={Boolean(errors.name)}
            readOnly={readOnly}
            maxLength={120}
            autoComplete="off"
            required
            className="h-10"
          />
          {errors.name && <FieldError>{errors.name}</FieldError>}
        </Field>
        <Field data-invalid={Boolean(errors.nit) || undefined}>
          <FieldLabel htmlFor="supplier-nit">
            NIT
            <HelpNotePopover title="¿Qué NIT escribo?" size="tall">
              El que sale en la factura del proveedor, con el número que va
              después del guion.
            </HelpNotePopover>
          </FieldLabel>
          <Input
            id="supplier-nit"
            name="nit"
            value={values.nit}
            onChange={(e) => set('nit', e.target.value)}
            aria-invalid={Boolean(errors.nit)}
            aria-describedby="supplier-nit-warning"
            readOnly={readOnly}
            maxLength={32}
            autoComplete="off"
            spellCheck={false}
            className="h-10 font-mono"
          />
          {errors.nit && <FieldError>{errors.nit}</FieldError>}
          <p
            id="supplier-nit-warning"
            aria-live="polite"
            className="text-xs text-maiz-ink empty:hidden"
          >
            {!readOnly && hasWrongCheckDigit(values.nit)
              ? 'El número después del guion no coincide con este NIT. Revísalo; igual puedes guardar.'
              : null}
          </p>
        </Field>
        {FIELDS.map((f) => (
          <Field key={f.name}>
            <FieldLabel htmlFor={`supplier-${f.name}`}>{f.label}</FieldLabel>
            <Input
              id={`supplier-${f.name}`}
              name={f.name}
              spellCheck={f.type !== 'email'}
              type={f.type}
              value={values[f.name]}
              onChange={(e) => set(f.name, e.target.value)}
              readOnly={readOnly}
              maxLength={f.max}
              autoComplete="off"
              className="h-10"
            />
          </Field>
        ))}
      </FieldGroup>

      {confirmingOff && supplier ? (
        <div
          role="group"
          aria-labelledby="supplier-off-title"
          className="flex flex-col gap-3 rounded-lg bg-paper-note p-3"
        >
          <p
            ref={confirmTitleRef}
            id="supplier-off-title"
            tabIndex={-1}
            className="font-bold outline-none"
          >
            ¿Desactivar este proveedor?
          </p>
          <p className="text-pretty">
            No aparecerá al registrar compras. Su historial se conserva.
          </p>
          {dirty && (
            <p className="text-pretty text-maiz-ink">
              Los cambios que no has guardado se perderán.
            </p>
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              size="lg"
              onClick={() => {
                setConfirmingOff(false)
                requestAnimationFrame(() => toggleRef.current?.focus())
              }}
            >
              Cancelar
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="lg"
              disabled={busy}
              onClick={() => void setActive(supplier.id, false)}
            >
              Desactivar proveedor
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-center justify-end gap-2">
          {supplier && !readOnly && (
            <Button
              ref={toggleRef}
              type="button"
              variant="ghost"
              size="lg"
              className="mr-auto"
              disabled={busy}
              onClick={() =>
                supplier.is_active
                  ? setConfirmingOff(true)
                  : void setActive(supplier.id, true)
              }
            >
              {supplier.is_active ? 'Desactivar' : 'Reactivar'}
            </Button>
          )}
          <Button type="button" variant="outline" size="lg" onClick={onClose}>
            {readOnly ? 'Cerrar' : 'Cancelar'}
          </Button>
          {!readOnly && (
            <Button type="submit" size="lg" disabled={busy}>
              {supplier ? 'Guardar cambios' : 'Crear proveedor'}
            </Button>
          )}
        </div>
      )}
    </form>
  )
}
