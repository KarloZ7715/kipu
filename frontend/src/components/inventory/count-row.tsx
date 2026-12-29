import { useOnError } from '@refinedev/core'
import { PlusIcon } from 'lucide-react'
import { type FormEvent, useEffect, useId, useRef, useState } from 'react'
import { Link } from 'react-router'
import { PaperNote, ReasonField } from '@/components/inventory/form-parts'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { formatShortDate } from '@/lib/dates'
import { milliToQtyString, parseQtyToMilli } from '@/lib/kardex'
import { formatDecimalInput } from '@/lib/money'
import {
  compareCount,
  comparisonLabel,
  formatMilli,
  parseQuantityInput,
  sumPresentations,
} from '@/lib/stock'
import { cn } from '@/lib/utils'
import { isUnconfirmed } from '@/lib/write-errors'
import { getCatalogErrorStatus, type Presentation } from '@/providers/data-provider'
import { countStock, type ProductBatch } from '@/providers/inventory-provider'
import { fieldProblems } from '@/providers/purchasing-provider'

/** The blind count of one balance: a product, or one of its lots, at a location. */
export function CountRow({
  rowKey,
  autoFocus,
  productId,
  productName,
  unit,
  balance,
  productActive,
  presentations,
  onDirtyChange,
  onSaved,
  onDispose,
}: {
  rowKey: string
  autoFocus: boolean
  productId: string
  productName: string
  unit: string
  balance: ProductBatch
  /** Undefined while unknown. A purchase is only suggested when true. */
  productActive: boolean | undefined
  /** Active presentations that hold more than one base unit. */
  presentations: Presentation[]
  onDirtyChange: (rowKey: string, dirty: boolean) => void
  onSaved: (rowKey: string) => void
  onDispose: (balance: ProductBatch) => void
}) {
  const refreshStock = useRefreshStock()
  const { mutate: checkError } = useOnError()
  const { showSuccess } = useKipuToast()
  const inputId = useId()
  const inputRef = useRef<HTMLInputElement>(null)
  const mounted = useRef(true)

  const [stock, setStock] = useState({
    quantity: balance.quantity,
    version: balance.stock_version,
  })
  const [value, setValue] = useState('')
  const [parts, setParts] = useState<Record<string, string>>({})
  const [partsOpen, setPartsOpen] = useState(false)
  const [note, setNote] = useState('')
  const [noteOpen, setNoteOpen] = useState(false)
  const [id, setId] = useState(() => crypto.randomUUID())
  const [acknowledged, setAcknowledged] = useState(false)
  const [pending, setPending] = useState(false)
  const [unconfirmed, setUnconfirmed] = useState(false)
  const [changed, setChanged] = useState<{ from: string; to: string } | null>(
    null,
  )
  const [error, setError] = useState<string | null>(null)
  const [refusedExpired, setRefusedExpired] = useState(false)
  const [saved, setSaved] = useState<string | null>(null)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const dirty = !saved && Boolean(value.trim() || pending || unconfirmed)
  useEffect(() => {
    onDirtyChange(rowKey, dirty)
    return () => onDirtyChange(rowKey, false)
  }, [rowKey, dirty, onDirtyChange])

  const system = parseQtyToMilli(stock.quantity)
  const typed = parseQuantityInput(value)
  const comparison = typed === null ? null : compareCount(system, typed)
  const blockedExpired =
    refusedExpired || (balance.is_expired && comparison?.status === 'short')
  const warnNegative = system < 0n && !acknowledged
  const frozen = pending || unconfirmed
  const invalidParts = Object.keys(parts).filter((key) => {
    // A trailing separator is a number still being typed.
    const typedPart = parts[key].trim().replace(/[.,]$/, '')
    return typedPart !== '' && parseQuantityInput(typedPart) === null
  })

  const edit = (next: string) => {
    setValue(next)
    setId(crypto.randomUUID())
    setError(null)
    setRefusedExpired(false)
  }

  const editPart = (key: string, next: string) => {
    const updated = { ...parts, [key]: next }
    setParts(updated)
    const total = sumPresentations(
      presentations.map((p) => ({
        factor: p.conversion_factor,
        count: updated[p.id] ?? '',
      })),
      updated.loose ?? '',
    )
    edit(total === null ? '' : formatDecimalInput(milliToQtyString(total)))
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (pending || saved || warnNegative) return
    if (typed === null) {
      setError('Escribe la cantidad contada, sin puntos de miles.')
      inputRef.current?.focus()
      return
    }
    if (blockedExpired) return
    setPending(true)
    setError(null)
    setChanged(null)
    try {
      const count = await countStock({
        id,
        product_id: productId,
        ...(balance.location_id ? { location_id: balance.location_id } : {}),
        ...(balance.batch_id ? { batch_id: balance.batch_id } : {}),
        counted_quantity: milliToQtyString(typed),
        stock_version: stock.version,
        ...(note.trim() ? { note: note.trim() } : {}),
      })
      refreshStock()
      const result = comparisonLabel(
        compareCount(
          parseQtyToMilli(count.system_quantity),
          parseQtyToMilli(count.counted_quantity),
        ),
      )
      showSuccess(`Conteo guardado: ${productName}. ${result}.`)
      if (!mounted.current) return
      setPending(false)
      setUnconfirmed(false)
      setSaved(result)
      onSaved(rowKey)
    } catch (err) {
      if (!mounted.current) return
      setPending(false)
      fail(err)
    }
  }

  const fail = (err: unknown) => {
    if (isUnconfirmed(err)) {
      setUnconfirmed(true)
      return
    }
    setUnconfirmed(false)
    const status = getCatalogErrorStatus(err)
    const problem = fieldProblems(err)[0]
    if (status === 409 && problem?.location === 'body.stock_version') {
      const now = problem.value as {
        current_quantity: string
        stock_version: string | null
      }
      setChanged({ from: stock.quantity, to: now.current_quantity })
      setStock({
        quantity: now.current_quantity,
        version: now.stock_version,
      })
      setId(crypto.randomUUID())
      // The person confirms or retypes: nothing is sent again on its own.
      requestAnimationFrame(() => {
        inputRef.current?.focus()
        inputRef.current?.select()
      })
      return
    }
    if (status === 409 && problem?.location === 'body.batch_id') {
      setRefusedExpired(true)
      return
    }
    if (status === 401) {
      checkError(err)
      setError('Tu sesión expiró. Inicia sesión de nuevo.')
    } else if (status === 403) {
      setError('Tu rol no permite contar este producto.')
    } else {
      setError('No pudimos guardar el conteo. Revisa la cantidad.')
    }
  }

  const heading = balance.lot_code ? (
    <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
      <span className="font-semibold">
        Lote <span className="font-mono">{balance.lot_code}</span>
      </span>
      {balance.expires_on && (
        <span className="text-muted-foreground">
          vence {formatShortDate(balance.expires_on)}
        </span>
      )}
      {balance.is_expired && (
        <span className="font-semibold text-maiz-ink">Vencido</span>
      )}
    </p>
  ) : null

  if (saved) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-2">
        {heading}
        <p role="status" className="text-sm font-semibold text-monte">
          Guardado. {saved}.
        </p>
      </div>
    )
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-3">
      {heading}
      {changed && (
        <PaperNote>
          El stock pasó de {formatMilli(parseQtyToMilli(changed.from))} a{' '}
          {formatMilli(parseQtyToMilli(changed.to))} mientras contabas. Cuenta
          otra vez.
        </PaperNote>
      )}
      {warnNegative ? (
        <div className="flex flex-col items-start gap-2">
          <PaperNote>
            Este producto está en negativo ({formatMilli(system)} {unit}).
            {productActive === false
              ? ' Está inactivo: cuéntalo para dejar su existencia real.'
              : ' Si te falta registrar una factura de compra, hazlo primero para no duplicar existencias al contar.'}
          </PaperNote>
          <div className="flex flex-wrap gap-2">
            {productActive && (
              <Button
                className="h-10"
                nativeButton={false}
                render={<Link to={`/compras/nueva?producto=${productId}`} />}
              >
                Registrar compra
              </Button>
            )}
            <Button
              type="button"
              variant="outline"
              className="h-10"
              onClick={() => setAcknowledged(true)}
            >
              Contar de todas formas
            </Button>
          </div>
        </div>
      ) : (
        <>
          {unconfirmed && (
            <PaperNote>
              No pudimos confirmar si el conteo se guardó. Reintenta sin cambiar
              los datos para no ajustar dos veces.
            </PaperNote>
          )}
          <fieldset disabled={frozen} className="flex min-w-0 flex-col gap-3">
            <Field data-invalid={error ? true : undefined}>
              <FieldLabel htmlFor={inputId}>Contado ({unit})</FieldLabel>
              <Input
                id={inputId}
                ref={inputRef}
                autoFocus={autoFocus || acknowledged}
                name="counted_quantity"
                inputMode="decimal"
                autoComplete="off"
                enterKeyHint="done"
                value={value}
                aria-invalid={error ? true : undefined}
                onChange={(e) => {
                  setParts({})
                  edit(e.target.value)
                }}
                className="h-14 max-w-64 bg-card text-[28px] font-extrabold tabular-nums md:text-[28px]"
              />
              {error && <FieldError>{error}</FieldError>}
            </Field>

            {presentations.length > 0 && (
              <div className="flex flex-col items-start gap-2">
                <Button
                  type="button"
                  variant="ghost"
                  className="h-10 text-monte"
                  aria-expanded={partsOpen}
                  onClick={() => setPartsOpen((open) => !open)}
                >
                  Contar por presentación
                </Button>
                {partsOpen && (
                  <div className="flex flex-wrap gap-3">
                    {[
                      ...presentations.map((p) => ({
                        key: p.id,
                        label: p.name,
                      })),
                      { key: 'loose', label: `Sueltas (${unit})` },
                    ].map((part) => (
                      <label
                        key={part.key}
                        className="flex w-32 flex-col gap-1 text-xs font-semibold"
                      >
                        {part.label}
                        <Input
                          inputMode="decimal"
                          autoComplete="off"
                          value={parts[part.key] ?? ''}
                          aria-invalid={
                            invalidParts.includes(part.key) || undefined
                          }
                          aria-describedby={
                            invalidParts.includes(part.key)
                              ? `${inputId}-parts-error`
                              : undefined
                          }
                          onChange={(e) => editPart(part.key, e.target.value)}
                          className="h-10 bg-card tabular-nums"
                        />
                      </label>
                    ))}
                  </div>
                )}
                {partsOpen && invalidParts.length > 0 && (
                  <FieldError id={`${inputId}-parts-error`}>
                    Escribe solo números, sin puntos de miles.
                  </FieldError>
                )}
              </div>
            )}

            {noteOpen ? (
              <ReasonField
                label="Nota (opcional)"
                autoFocus
                value={note}
                onChange={(next) => {
                  setNote(next)
                  setId(crypto.randomUUID())
                }}
                placeholder="Ej. Había una caja en la bodega de atrás"
              />
            ) : (
              <Button
                type="button"
                variant="ghost"
                className="h-10 self-start text-monte"
                onClick={() => setNoteOpen(true)}
              >
                <PlusIcon data-icon="inline-start" />
                Agregar nota
              </Button>
            )}
          </fieldset>

          <div aria-live="polite">
            {comparison && typed !== null && (
              <p
                className={cn(
                  'rounded-lg border border-border bg-card px-3.5 py-2.5 text-sm tabular-nums',
                  comparison.status === 'match' && 'bg-monte-tint',
                )}
              >
                Sistema {formatMilli(system)} · Contado {formatMilli(typed)} ·{' '}
                <strong
                  className={
                    comparison.status === 'match'
                      ? 'text-monte'
                      : 'text-maiz-ink'
                  }
                >
                  {comparisonLabel(comparison)}
                </strong>
                {comparison.status === 'over' && productActive && (
                  <>
                    . ¿Llegó mercancía{' '}
                    <Link
                      to={`/compras/nueva?producto=${productId}`}
                      className="font-semibold text-monte underline underline-offset-4"
                    >
                      sin registrar
                    </Link>
                    ?
                  </>
                )}
              </p>
            )}
          </div>

          {blockedExpired && (
            <div role="alert" className="flex flex-col items-start gap-2">
              <p className="text-sm text-destructive">
                No puedes descontar un lote vencido aquí. Regístralo como baja
                autorizada.
              </p>
              <Button
                type="button"
                variant="outline"
                className="h-10"
                onClick={() => onDispose(balance)}
              >
                Dar de baja lote
              </Button>
            </div>
          )}

          <Button
            type="submit"
            size="lg"
            className="h-11 self-start"
            disabled={pending || Boolean(blockedExpired)}
          >
            {pending && <Spinner data-icon="inline-start" />}
            {unconfirmed ? 'Reintentar' : 'Guardar conteo'}
          </Button>
        </>
      )}
    </form>
  )
}
