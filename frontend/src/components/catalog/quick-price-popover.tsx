import { useInvalidate, useOnError } from '@refinedev/core'
import { CheckIcon, PencilIcon } from 'lucide-react'
import { type FormEvent, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Spinner } from '@/components/ui/spinner'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { formatCop, formatCopInput, parseCopInputToCents } from '@/lib/money'
import {
  getPresentation,
  mapCatalogErrorMessage,
  type Presentation,
  updatePresentation,
} from '@/providers/data-provider'

export function QuickPricePopover({
  productName,
  presentation,
  canEdit,
  onOpenChange,
  onSaved,
}: {
  productName: string
  presentation: Presentation
  canEdit: boolean
  onOpenChange?: (open: boolean) => void
  onSaved: () => void | Promise<void>
}) {
  const [open, setOpen] = useState(false)
  const [rawValue, setRawValue] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const savingRef = useRef(false)
  const lastKeyTimeRef = useRef(0)
  const rapidDigitsRef = useRef(0)

  const { showPriceUpdated, showError } = useKipuToast()
  const { mutate: checkError } = useOnError()
  const invalidate = useInvalidate()

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      setRawValue(formatCopInput(presentation.sale_price_cents))
      setError(null)
      rapidDigitsRef.current = 0
      requestAnimationFrame(() => {
        inputRef.current?.focus()
        inputRef.current?.select()
      })
    }
    setOpen(nextOpen)
    onOpenChange?.(nextOpen)
  }

  if (!canEdit) {
    return (
      <span className="font-bold tabular-nums text-foreground">
        {formatCop(presentation.sale_price_cents)}
      </span>
    )
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    event.stopPropagation()
    if (savingRef.current) return

    const nextCents = parseCopInputToCents(rawValue)
    if (nextCents === null || nextCents < 0) {
      setError('Ingresa un precio válido en COP (usa puntos solo para miles).')
      return
    }

    const previousCents = presentation.sale_price_cents
    if (nextCents === previousCents) {
      handleOpenChange(false)
      return
    }

    savingRef.current = true
    setSaving(true)
    setError(null)
    try {
      const fresh = await getPresentation(presentation.id)
      if (fresh.sale_price_cents !== previousCents) {
        await invalidate({
          resource: 'products',
          id: fresh.product_id,
          invalidates: ['detail'],
        })
        await onSaved()
        setError('El precio cambió en otra sesión. Revisa el valor actual.')
        return
      }

      await updatePresentation(fresh.id, {
        name: fresh.name,
        conversion_factor: fresh.conversion_factor,
        barcode: fresh.barcode,
        sale_price_cents: nextCents,
        price_includes_tax: fresh.price_includes_tax,
        tax_type: fresh.tax_type,
        tax_rate: fresh.tax_rate,
        is_active: fresh.is_active,
      })

      handleOpenChange(false)
      await invalidate({
        resource: 'products',
        id: fresh.product_id,
        invalidates: ['detail'],
      })
      await onSaved()

      showPriceUpdated({
        title: `${productName} · ${presentation.name}`,
        before: formatCop(previousCents),
        after: formatCop(nextCents),
        onUndo: async () => {
          try {
            const fresh = await getPresentation(presentation.id)
            if (fresh.sale_price_cents !== nextCents) {
              showError('El precio ya cambió después; no se deshizo.')
              return
            }
            await updatePresentation(fresh.id, {
              name: fresh.name,
              conversion_factor: fresh.conversion_factor,
              barcode: fresh.barcode,
              sale_price_cents: previousCents,
              price_includes_tax: fresh.price_includes_tax,
              tax_type: fresh.tax_type,
              tax_rate: fresh.tax_rate,
              is_active: fresh.is_active,
            })
            await invalidate({
              resource: 'products',
              id: fresh.product_id,
              invalidates: ['detail'],
            })
            await onSaved()
          } catch (undoErr) {
            checkError(undoErr)
            showError(
              mapCatalogErrorMessage(
                undoErr,
                'No pudimos deshacer el cambio de precio.',
              ),
            )
          }
        },
      })
    } catch (err) {
      checkError(err)
      setError(
        mapCatalogErrorMessage(
          err,
          'No pudimos guardar el precio. Intenta de nuevo.',
        ),
      )
    } finally {
      savingRef.current = false
      setSaving(false)
    }
  }

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger
        render={
          <button
            type="button"
            onClick={(e) => e.stopPropagation()}
            aria-label={`Cambiar precio de ${productName} (${presentation.name}): ${formatCop(presentation.sale_price_cents)}`}
            className="group/price inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-right font-bold tabular-nums text-foreground transition-colors hover:bg-monte-tint hover:text-monte focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-monte"
          />
        }
      >
        <span>{formatCop(presentation.sale_price_cents)}</span>
        <PencilIcon className="size-3.5 text-muted-foreground opacity-0 transition-opacity group-hover/price:opacity-100 group-focus-visible/price:opacity-100" />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        side="bottom"
        sideOffset={6}
        className="w-64 p-3"
        onClick={(e) => e.stopPropagation()}
      >
        <form onSubmit={handleSubmit} className="flex flex-col gap-2.5">
          <PopoverHeader>
            <PopoverTitle className="text-xs font-semibold text-muted-foreground">
              Precio rápido · {presentation.name}
            </PopoverTitle>
          </PopoverHeader>
          <div className="relative flex items-center">
            <span
              aria-hidden="true"
              className="pointer-events-none absolute left-3 text-base font-bold text-muted-foreground"
            >
              $
            </span>
            <Input
              ref={inputRef}
              type="text"
              inputMode="numeric"
              autoComplete="off"
              aria-label="Nuevo precio en pesos COP"
              aria-invalid={Boolean(error)}
              value={rawValue}
              onChange={(e) => {
                setRawValue(e.target.value)
                if (error) setError(null)
              }}
              onKeyDown={(e) => {
                const now = performance.now()
                if (e.key.length === 1 && /\d/.test(e.key)) {
                  if (now - lastKeyTimeRef.current < 65) {
                    rapidDigitsRef.current += 1
                  } else {
                    rapidDigitsRef.current = 1
                  }
                  lastKeyTimeRef.current = now
                } else if (e.key === 'Enter') {
                  if (e.nativeEvent.isComposing) {
                    e.preventDefault()
                    return
                  }
                  if (rapidDigitsRef.current >= 8) {
                    e.preventDefault()
                    rapidDigitsRef.current = 0
                    setError('Parece un código de barras, no un precio.')
                  }
                }
              }}
              className="h-10 pl-7 text-right text-lg font-extrabold tabular-nums"
              placeholder="0"
            />
          </div>
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          )}
          <div className="flex items-center justify-end gap-1.5">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => handleOpenChange(false)}
              disabled={saving}
            >
              Cancelar
            </Button>
            <Button type="submit" size="sm" disabled={saving}>
              {saving ? (
                <Spinner data-icon="inline-start" />
              ) : (
                <CheckIcon data-icon="inline-start" />
              )}
              Guardar
            </Button>
          </div>
        </form>
      </PopoverContent>
    </Popover>
  )
}
