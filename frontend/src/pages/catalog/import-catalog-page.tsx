import { useGetIdentity, useInvalidate, useOnError } from '@refinedev/core'
import {
  AlertCircleIcon,
  AlertTriangleIcon,
  ArrowLeftIcon,
  CheckCircle2Icon,
  DownloadIcon,
  FileSpreadsheetIcon,
  UploadIcon,
} from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'react-router'
import { RestrictedAccess } from '@/components/state-blocks'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { Spinner } from '@/components/ui/spinner'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import {
  FILE_ERROR_MESSAGES,
  formatRowErrorMessage,
  formatWarningMessage,
  getColumnLabel,
} from '@/lib/catalog-import-messages'
import {
  type BaseUnit,
  formatCop,
  formatFactor,
  getBaseUnitShortLabel,
  getTaxTypeMeta,
  type TaxType,
} from '@/lib/money'
import { cn } from '@/lib/utils'
import type { Principal } from '@/providers/auth-provider'
import {
  type CatalogHttpError,
  commitCatalogImport,
  getImportTemplateUrl,
  type ImportCommitResult,
  type ImportValidationReport,
  isConflictError,
  validateCatalogImport,
} from '@/providers/data-provider'

const MAX_FILE_BYTES = 5 * 1024 * 1024

const TEMPLATE_FORMATS = [
  ['xlsx', 'Plantilla Excel (.xlsx)'],
  ['csv', 'Plantilla CSV'],
] as const

const ERROR_TABLE_HEADERS = ['Fila', 'Columna', 'Valor', 'Detalle'] as const

function mapFileLevelError(err: unknown): string {
  const httpErr = err as CatalogHttpError | undefined
  const status = httpErr?.statusCode
  if (status === undefined) {
    return 'No pudimos conectar con el servidor. Revisa tu conexión e inténtalo de nuevo.'
  }
  if (status === 413) {
    return 'El archivo supera el límite de 5 MB.'
  }
  const problem = httpErr?.problemErrors?.[0]
  const code = problem?.location ?? ''
  if (code === 'missing_headers') {
    const missing = problem?.value
    if (Array.isArray(missing) && missing.length > 0) {
      return `Faltan columnas obligatorias: ${missing.join(', ')}.`
    }
  }
  // Before the status: a disabled lots module is also a 403.
  if (code in FILE_ERROR_MESSAGES) {
    return FILE_ERROR_MESSAGES[code]
  }
  if (status === 403) {
    return 'No tienes permiso para importar productos.'
  }
  if (status === 401) {
    return 'Tu sesión expiró. Inicia sesión de nuevo.'
  }
  return 'No pudimos procesar el archivo. Verifica el formato e inténtalo de nuevo.'
}

function formatCostMicros(micros: number): string {
  const big = BigInt(micros)
  const pesos = big / 1_000_000n
  const remMicros = big % 1_000_000n
  const wholeFormatted = formatCop(Number(pesos * 100n))
  if (remMicros === 0n) return wholeFormatted
  const frac = remMicros.toString().padStart(6, '0').replace(/0+$/, '')
  return `${wholeFormatted},${frac}`
}

function formatMilliQty(milli: number): string {
  const big = BigInt(milli)
  const whole = big / 1000n
  const frac = Number(big % 1000n)
  if (frac === 0) return whole.toLocaleString('es-CO')
  const fracStr = frac.toString().padStart(3, '0').replace(/0+$/, '')
  return `${whole.toLocaleString('es-CO')},${fracStr}`
}

export function ImportCatalogPage() {
  const { data: identity } = useGetIdentity<Principal>()
  const { mutate: checkError } = useOnError()
  const invalidate = useInvalidate()
  const { showSuccess, showError } = useKipuToast()

  const canEdit = identity?.role === 'owner' || identity?.role === 'admin'

  const fileInputRef = useRef<HTMLInputElement>(null)
  const requestSeqRef = useRef(0)
  const [isDragging, setIsDragging] = useState(false)
  const [selectedFile, setSelectedFile] = useState<File | null>(null)
  const [fileError, setFileError] = useState<string | null>(null)
  const [isValidating, setIsValidating] = useState(false)
  const [report, setReport] = useState<ImportValidationReport | null>(null)
  const [isCommitting, setIsCommitting] = useState(false)
  const [commitResult, setCommitResult] = useState<ImportCommitResult | null>(
    null,
  )

  const isBusy = isValidating || isCommitting

  async function handleFileSelected(picked: File | null | undefined) {
    if (!picked || isBusy) return
    setFileError(null)
    setCommitResult(null)
    setReport(null)

    if (picked.size === 0) {
      setSelectedFile(null)
      setFileError('El archivo está vacío.')
      return
    }
    if (picked.size > MAX_FILE_BYTES) {
      setSelectedFile(null)
      setFileError('El archivo supera el límite de 5 MB.')
      return
    }

    let stableFile: File
    try {
      const buffer = await picked.arrayBuffer()
      stableFile = new File([buffer], picked.name, {
        type: picked.type || 'application/octet-stream',
      })
    } catch {
      setSelectedFile(null)
      setFileError('No pudimos leer el archivo seleccionado.')
      return
    }

    setSelectedFile(stableFile)
    await runValidation(stableFile)
  }

  async function runValidation(file: File) {
    const seq = ++requestSeqRef.current
    setIsValidating(true)
    setFileError(null)
    try {
      const result = await validateCatalogImport(file)
      if (seq !== requestSeqRef.current) return
      setReport(result)
    } catch (err) {
      if (seq !== requestSeqRef.current) return
      checkError(err)
      setReport(null)
      setFileError(mapFileLevelError(err))
    } finally {
      if (seq === requestSeqRef.current) {
        setIsValidating(false)
      }
    }
  }

  async function handleCommit() {
    if (!selectedFile || !report?.valid || isBusy) return
    const seq = ++requestSeqRef.current
    setIsCommitting(true)
    setFileError(null)
    try {
      const result = await commitCatalogImport(selectedFile)
      if (seq !== requestSeqRef.current) return
      setCommitResult(result)
      await Promise.all([
        invalidate({ resource: 'products', invalidates: ['list'] }),
        invalidate({ resource: 'categories', invalidates: ['list'] }),
      ])
      showSuccess(
        `Importamos ${result.products_created} ${result.products_created === 1 ? 'producto' : 'productos'}.`,
      )
    } catch (err) {
      if (seq !== requestSeqRef.current) return
      checkError(err)
      if (isConflictError(err)) {
        showError('El catálogo cambió mientras revisabas. Actualizamos la validación.')
        await runValidation(selectedFile)
      } else {
        setFileError(mapFileLevelError(err))
      }
    } finally {
      if (seq === requestSeqRef.current) {
        setIsCommitting(false)
      }
    }
  }

  function handleReset() {
    requestSeqRef.current++
    setSelectedFile(null)
    setReport(null)
    setFileError(null)
    setCommitResult(null)
    if (fileInputRef.current) {
      fileInputRef.current.value = ''
    }
  }

  if (identity && !canEdit) {
    return (
      <RestrictedAccess title="Sin acceso a importar">
        Solo administradores y propietarios pueden importar productos.
      </RestrictedAccess>
    )
  }

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-5 px-5 py-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            nativeButton={false}
            render={<Link to="/catalogo/productos" />}
          >
            <ArrowLeftIcon data-icon="inline-start" />
            Productos
          </Button>
          <h1 className="text-xl font-extrabold tracking-tight text-foreground">
            Importar catálogo
          </h1>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {TEMPLATE_FORMATS.map(([format, label]) => (
            <Button
              key={format}
              variant="outline"
              size="sm"
              nativeButton={false}
              render={<a href={getImportTemplateUrl(format)} download />}
            >
              <DownloadIcon data-icon="inline-start" />
              {label}
            </Button>
          ))}
        </div>
      </div>

      {/* Success screen */}
      {commitResult ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-5 py-10 text-center">
            <div className="flex size-11 items-center justify-center rounded-full bg-monte/10 text-monte">
              <CheckCircle2Icon className="size-6" />
            </div>
            <h2 className="font-hand text-3xl font-bold text-monte">
              ¡Catálogo importado!
            </h2>

            <div className="grid w-full max-w-2xl grid-cols-2 gap-3 sm:grid-cols-5">
              <MetricTile label="Productos" value={commitResult.products_created} />
              <MetricTile
                label="Presentaciones"
                value={commitResult.presentations_created}
              />
              <MetricTile
                label="Categorías"
                value={commitResult.categories_created}
              />
              <MetricTile
                label="Movimientos"
                value={commitResult.movements_created}
              />
              <MetricTile label="Saldos" value={commitResult.balances_created} />
            </div>

            <div className="flex flex-wrap items-center justify-center gap-2 pt-2">
              <Button
                nativeButton={false}
                render={<Link to="/catalogo/productos" />}
              >
                Ir a productos
              </Button>
              <Button variant="outline" onClick={handleReset}>
                Importar otro archivo
              </Button>
            </div>
          </CardContent>
        </Card>
      ) : (
        <>
          {/* Upload dropzone */}
          <div className="flex flex-col gap-3">
            <input
              ref={fileInputRef}
              type="file"
              tabIndex={-1}
              aria-hidden="true"
              accept=".xlsx,.csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,text/csv"
              className="sr-only"
              onChange={(e) => {
                const picked = e.target.files?.[0]
                e.target.value = ''
                void handleFileSelected(picked)
              }}
            />

            <button
              type="button"
              disabled={isBusy}
              onClick={() => fileInputRef.current?.click()}
              onDragOver={(e) => {
                e.preventDefault()
                if (!isBusy) setIsDragging(true)
              }}
              onDragLeave={() => setIsDragging(false)}
              onDrop={(e) => {
                e.preventDefault()
                setIsDragging(false)
                if (!isBusy) void handleFileSelected(e.dataTransfer.files?.[0])
              }}
              className={cn(
                'flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed bg-card px-6 py-7 text-center transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                isDragging
                  ? 'border-primary bg-primary/5'
                  : 'border-border hover:border-primary/50 hover:bg-muted/20',
                isBusy && 'cursor-not-allowed opacity-60',
              )}
            >
              {isValidating ? (
                <div
                  aria-live="polite"
                  className="flex flex-col items-center gap-2"
                >
                  <Spinner className="size-5 text-primary" />
                  <span className="text-sm font-semibold text-foreground">
                    Validando {selectedFile?.name}...
                  </span>
                </div>
              ) : (
                <>
                  <div className="flex size-9 items-center justify-center rounded-full bg-muted text-muted-foreground">
                    {selectedFile ? (
                      <FileSpreadsheetIcon className="size-4" />
                    ) : (
                      <UploadIcon className="size-4" />
                    )}
                  </div>
                  <span className="text-sm font-semibold text-foreground">
                    {selectedFile
                      ? selectedFile.name
                      : 'Selecciona o arrastra un archivo .xlsx o .csv'}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    Máx. 5 MB y 5.000 filas. Costo y stock inicial en la
                    presentación de cada fila.
                  </span>
                </>
              )}
            </button>

            {fileError && (
              <div
                role="alert"
                className="flex items-start gap-2.5 rounded-md border border-destructive/30 bg-destructive/5 px-3.5 py-2.5 text-sm text-destructive"
              >
                <AlertCircleIcon className="mt-0.5 size-4 shrink-0" />
                <span>{fileError}</span>
              </div>
            )}
          </div>

          {/* Validation report */}
          {report && (
            <Card>
              <CardHeader>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <CardTitle className="text-base">Revisión previa</CardTitle>
                    {!report.valid && (
                      <Badge variant="destructive">
                        {report.error_count === 1
                          ? '1 error'
                          : `${report.error_count} errores`}
                      </Badge>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={isBusy}
                      onClick={() => fileInputRef.current?.click()}
                    >
                      Cambiar archivo
                    </Button>
                    <Button
                      size="sm"
                      disabled={!report.valid || isBusy}
                      onClick={() => void handleCommit()}
                    >
                      {isCommitting ? (
                        <>
                          <Spinner data-icon="inline-start" />
                          Importando...
                        </>
                      ) : (
                        <>
                          Importar {report.summary.products}{' '}
                          {report.summary.products === 1
                            ? 'producto'
                            : 'productos'}
                        </>
                      )}
                    </Button>
                  </div>
                </div>
              </CardHeader>

              <CardContent className="flex flex-col gap-5">
                {/* Summary strip */}
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <MetricTile label="Filas" value={report.summary.rows} />
                  <MetricTile label="Productos" value={report.summary.products} />
                  <MetricTile
                    label="Presentaciones"
                    value={report.summary.presentations}
                  />
                  <MetricTile
                    label="Con stock inicial"
                    value={report.summary.products_with_stock}
                  />
                </div>

                {report.summary.new_categories.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5 text-xs">
                    <span className="font-medium text-muted-foreground">
                      Categorías nuevas:
                    </span>
                    {report.summary.new_categories.map((cat) => (
                      <Badge key={cat} variant="outline">
                        {cat}
                      </Badge>
                    ))}
                  </div>
                )}

                {/* Warnings */}
                {report.warnings.length > 0 && (
                  <div className="flex flex-col gap-1.5 rounded-md border border-amber-500/30 bg-amber-500/5 px-3.5 py-2.5 text-xs text-foreground">
                    <div className="flex items-center gap-1.5 font-semibold">
                      <AlertTriangleIcon className="size-3.5 text-amber-600" />
                      <span>Advertencias ({report.warnings.length})</span>
                    </div>
                    <ul className="flex list-disc flex-col gap-1 pl-5 text-muted-foreground">
                      {report.warnings.slice(0, 10).map((w, idx) => (
                        <li key={`${w.row}-${w.column}-${idx}`}>
                          <span className="font-medium tabular-nums text-foreground">
                            Fila {w.row}
                          </span>{' '}
                          ({getColumnLabel(w.column)}):{' '}
                          {formatWarningMessage(w)}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}

                {/* Errors table */}
                {report.errors.length > 0 && (
                  <div className="flex flex-col gap-2">
                    <div className="flex items-center justify-between gap-2">
                      <h3 className="text-sm font-bold text-destructive">
                        Errores por fila
                      </h3>
                      {report.error_count > report.errors.length && (
                        <span className="text-xs tabular-nums text-muted-foreground">
                          Primeros {report.errors.length} de {report.error_count}
                        </span>
                      )}
                    </div>

                    <div
                      tabIndex={0}
                      role="region"
                      aria-label="Tabla de errores de validación"
                      className="max-h-80 overflow-auto rounded-md border border-destructive/25"
                    >
                      <table className="w-full border-separate border-spacing-0 text-xs">
                        <thead className="sticky top-0 bg-muted/90 backdrop-blur-xs">
                          <tr className="text-left text-muted-foreground">
                            {ERROR_TABLE_HEADERS.map((label) => (
                              <th
                                key={label}
                                className="border-b border-border px-3 py-2 font-semibold"
                              >
                                {label}
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody>
                          {report.errors.map((err, idx) => (
                            <tr
                              key={`${err.row}-${err.column}-${err.code}-${idx}`}
                              className="odd:bg-background even:bg-muted/20"
                            >
                              <td className="border-b border-border/60 px-3 py-2 font-semibold tabular-nums">
                                {err.row}
                              </td>
                              <td className="border-b border-border/60 px-3 py-2">
                                {getColumnLabel(err.column)}
                              </td>
                              <td className="border-b border-border/60 px-3 py-2 font-mono text-muted-foreground">
                                {err.value || '—'}
                              </td>
                              <td className="border-b border-border/60 px-3 py-2 text-destructive">
                                {formatRowErrorMessage(err)}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}

                {/* Sample preview table */}
                {report.sample.length > 0 && (
                  <>
                    <Separator />
                    <div className="flex flex-col gap-2">
                      <div className="flex items-center justify-between gap-2">
                        <h3 className="text-sm font-bold text-foreground">
                          Muestra ({report.sample.length}{' '}
                          {report.sample.length === 1 ? 'fila' : 'filas'})
                        </h3>
                        <span className="text-xs text-muted-foreground">
                          Costo y stock convertidos a unidad base
                        </span>
                      </div>

                      <div
                        tabIndex={0}
                        role="region"
                        aria-label="Muestra de filas normalizadas"
                        className="overflow-x-auto rounded-md border border-border"
                      >
                        <table className="w-full border-separate border-spacing-0 text-xs">
                          <thead className="bg-muted/60">
                            <tr className="text-left text-muted-foreground">
                              <th className="border-b border-border px-3 py-2 font-semibold">
                                Fila
                              </th>
                              <th className="border-b border-border px-3 py-2 font-semibold">
                                Producto
                              </th>
                              <th className="border-b border-border px-3 py-2 font-semibold">
                                Presentación
                              </th>
                              <th className="border-b border-border px-3 py-2 font-semibold">
                                Código
                              </th>
                              <th className="border-b border-border px-3 py-2 text-right font-semibold">
                                Precio venta
                              </th>
                              <th className="border-b border-border px-3 py-2 font-semibold">
                                IVA
                              </th>
                              <th className="border-b border-border px-3 py-2 text-right font-semibold">
                                Costo / u. base
                              </th>
                              <th className="border-b border-border px-3 py-2 text-right font-semibold">
                                Stock (u. base)
                              </th>
                            </tr>
                          </thead>
                          <tbody>
                            {report.sample.map((row) => {
                              const unitShort = getBaseUnitShortLabel(
                                row.base_unit as BaseUnit,
                              )
                              const taxMeta = getTaxTypeMeta(
                                row.tax_type as TaxType,
                              )
                              return (
                                <tr
                                  key={row.row}
                                  className="odd:bg-background even:bg-muted/20"
                                >
                                  <td className="border-b border-border/60 px-3 py-2 tabular-nums text-muted-foreground">
                                    {row.row}
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2">
                                    <div className="font-medium text-foreground">
                                      {row.product_name}
                                    </div>
                                    {row.category && (
                                      <div className="text-[11px] text-muted-foreground">
                                        {row.category}
                                      </div>
                                    )}
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2">
                                    <span>{row.presentation}</span>
                                    <span className="ml-1 tabular-nums text-muted-foreground">
                                      (×{formatFactor(row.conversion_factor)}{' '}
                                      {unitShort})
                                    </span>
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2 font-mono text-muted-foreground">
                                    {row.barcode || '—'}
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2 text-right font-medium tabular-nums">
                                    {formatCop(row.sale_price_cents)}
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2 text-muted-foreground">
                                    {row.tax_type === 'inc'
                                      ? `INC ${row.tax_rate}%`
                                      : taxMeta.shortLabel}
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2 text-right tabular-nums text-muted-foreground">
                                    {row.initial_cost_micros !== undefined
                                      ? formatCostMicros(row.initial_cost_micros)
                                      : '—'}
                                  </td>
                                  <td className="border-b border-border/60 px-3 py-2 text-right tabular-nums">
                                    {row.initial_stock_milli !== undefined
                                      ? `${formatMilliQty(row.initial_stock_milli)} ${unitShort}`
                                      : '—'}
                                  </td>
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      </div>
                    </div>
                  </>
                )}
              </CardContent>
            </Card>
          )}
        </>
      )}
    </div>
  )
}

function MetricTile({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex flex-col gap-0.5 rounded-md bg-muted/40 px-3 py-2.5 text-left">
      <span className="text-[11px] font-medium text-muted-foreground">
        {label}
      </span>
      <span className="text-lg font-extrabold tracking-tight tabular-nums text-foreground">
        {value.toLocaleString('es-CO')}
      </span>
    </div>
  )
}
