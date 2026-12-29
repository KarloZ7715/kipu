import { useOnError } from '@refinedev/core'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { useKipuToast } from '@/hooks/use-kipu-toast'
import type { usePurchaseDraft } from '@/hooks/use-purchase-draft'
import { useRefreshStock } from '@/hooks/use-refresh-stock'
import { todayInColombia } from '@/lib/dates'
import {
  buildPurchaseBody,
  type DraftErrors,
  hasErrors,
  lookUpSubmission,
  matchesPurchase,
  NO_ERRORS,
  type PurchaseDraft,
  syncConversionFactors,
  validateDraft,
} from '@/lib/purchase-draft'
import {
  getCatalogErrorStatus,
  type ProductDetail,
} from '@/providers/data-provider'
import type { PurchaseDetail } from '@/providers/inventory-provider'
import {
  createPurchase,
  fieldProblems,
  getPurchase,
  lotConflictValue,
} from '@/providers/purchasing-provider'

export type SubmissionNotice =
  | { kind: 'message'; text: string }
  | { kind: 'duplicate_invoice'; invoice: string }
  | { kind: 'lot_conflict'; lineKey: string; lotCode: string; expiresOn: string }

const GENERIC = 'No pudimos registrar la compra. Revisa los datos.'
const MANY_LOCATIONS =
  'Este negocio tiene varias sedes y Kipu aún no permite elegir una aquí.'
const CATALOG_CHANGED = 'El catálogo cambió. Revisa y vuelve a registrar.'
const UNCHECKED_PRESENTATIONS =
  'No pudimos revisar las presentaciones. Revisa tu conexión y vuelve a registrar.'

const LINE_PROBLEMS = {
  presentation_id: [
    'presentation',
    'Este producto ya no está activo. Quítalo de la compra.',
  ],
  quantity: ['quantity', 'Revisa la cantidad.'],
  unit_cost_cents: ['cost', 'Revisa el costo.'],
  tax_type: ['tax', 'Revisa el IVA.'],
  tax_rate: ['tax', 'Revisa la tarifa.'],
  lot_code: ['lotCode', 'Revisa el lote.'],
  expires_on: ['expiresOn', 'Revisa la fecha de vencimiento.'],
} as const

const HEADER_PROBLEMS = {
  supplier_id: ['supplier', 'Elige un proveedor activo.'],
  supplier_invoice_number: ['invoice', 'Revisa el número de factura.'],
  purchased_on: ['date', 'Revisa la fecha.'],
  items: ['lines', 'Revisa los productos de la compra.'],
} as const

const LINE_LOCATION = /^body\.items\[(\d+)\](?:\.(\w+))?$/

function serverErrors(
  locations: string[],
  posted: PurchaseDraft,
): DraftErrors {
  const errors: DraftErrors = { header: {}, lines: {} }
  for (const location of locations) {
    const match = LINE_LOCATION.exec(location)
    if (match) {
      const line = posted.lines[Number(match[1])]
      const problem =
        LINE_PROBLEMS[(match[2] ?? 'quantity') as keyof typeof LINE_PROBLEMS]
      if (line && problem) {
        errors.lines[line.key] = {
          ...errors.lines[line.key],
          [problem[0]]: problem[1],
        }
      }
      continue
    }
    const problem =
      HEADER_PROBLEMS[
        location.replace('body.', '') as keyof typeof HEADER_PROBLEMS
      ]
    if (problem) errors.header[problem[0]] = problem[1]
  }
  return errors
}

/** Posts the draft once, and finds out what happened when the answer is lost. */
export function usePurchaseSubmission({
  store,
  onErrors,
  refreshProducts,
  loadProducts,
}: {
  store: ReturnType<typeof usePurchaseDraft>
  onErrors: (errors: DraftErrors) => void
  refreshProducts: () => Promise<void>
  /** Reads the catalog as it is now, rejecting when it cannot. */
  loadProducts: (ids: string[]) => Promise<Map<string, ProductDetail>>
}) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const refreshStock = useRefreshStock()
  const { mutate: checkError } = useOnError()
  const { showSuccess, showError } = useKipuToast()
  const [notice, setNotice] = useState<SubmissionNotice | null>(null)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [isChecking, setIsChecking] = useState(false)
  // Covers both posting and looking up: the draft must not change meanwhile.
  const isSubmittingRef = useRef(false)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const openPurchase = (id: string) => {
    store.finish()
    void queryClient.invalidateQueries({ queryKey: ['purchases'] })
    refreshStock()
    if (mounted.current) void navigate(`/compras?compra=${id}`)
  }

  const succeed = (id: string) => {
    openPurchase(id)
    showSuccess('Compra registrada', {
      label: 'Registrar otra',
      onClick: () => void navigate('/compras/nueva'),
    })
  }

  const resolveExisting = (posted: PurchaseDraft, found: PurchaseDetail) => {
    if (matchesPurchase(posted, found)) {
      succeed(found.id)
      return
    }
    openPurchase(found.id)
    showError(
      'Esta compra ya se había registrado con otros datos. Tus últimos cambios no se guardaron.',
    )
  }

  const setUnconfirmed = (unconfirmed: boolean) =>
    store.update((draft) => ({ ...draft, unconfirmed }))

  const message = (text: string) => setNotice({ kind: 'message', text })

  const handleConflict = async (err: unknown, posted: PurchaseDraft) => {
    const problems = fieldProblems(err)
    const at = (location: string) =>
      problems.find((p) => p.location === location)

    if (at('body.id')) {
      try {
        resolveExisting(posted, await getPurchase(posted.id))
      } catch {
        setUnconfirmed(true)
      }
      return
    }
    if (at('body.supplier_invoice_number')) {
      const invoice = posted.invoiceNumber.trim()
      setNotice({ kind: 'duplicate_invoice', invoice })
      onErrors({
        header: { invoice: `Este proveedor ya tiene la factura ${invoice}` },
        lines: {},
      })
      return
    }
    if (at('body.location_id')) {
      message(MANY_LOCATIONS)
      return
    }
    for (const problem of problems) {
      const match = LINE_LOCATION.exec(problem.location)
      const line = match && posted.lines[Number(match[1])]
      const conflict = lotConflictValue(problem.value)
      if (line && match[2] === 'expires_on' && conflict) {
        setNotice({ kind: 'lot_conflict', lineKey: line.key, ...conflict })
        return
      }
    }
    if (problems.length === 0) {
      message(CATALOG_CHANGED)
      await refreshProducts()
      return
    }
    message(GENERIC)
  }

  const handleFailure = async (err: unknown, posted: PurchaseDraft) => {
    const status = getCatalogErrorStatus(err)
    // No answer, or the server failed midway: the purchase may have posted,
    // so the draft stays unconfirmed.
    if (status === undefined || status >= 500 || status === 408) return
    setUnconfirmed(false)
    if (status === 401) {
      checkError(err)
    } else if (status === 403) {
      message('No tienes permiso para registrar compras.')
    } else if (status === 409) {
      await handleConflict(err, posted)
    } else if (status === 422) {
      const locations = fieldProblems(err).map((p) => p.location)
      if (locations.includes('body.location_id')) {
        message(MANY_LOCATIONS)
        return
      }
      if (locations.some((l) => /\.(lot_code|expires_on)$/.test(l))) {
        await refreshProducts()
      }
      const errors = serverErrors(locations, posted)
      onErrors(errors)
      if (!hasErrors(errors)) message(GENERIC)
    } else {
      message(GENERIC)
    }
  }

  /** False when the posting must not go ahead. */
  const presentationsUnchanged = async (posted: PurchaseDraft) => {
    let products: Map<string, ProductDetail>
    try {
      products = await loadProducts([
        ...new Set(posted.lines.map((l) => l.productId)),
      ])
    } catch (err) {
      if (getCatalogErrorStatus(err) === 401) checkError(err)
      else message(UNCHECKED_PRESENTATIONS)
      return false
    }
    const { changed } = syncConversionFactors(posted, products)
    if (changed.length === 0) return true
    store.update((draft) => syncConversionFactors(draft, products).draft)
    message(
      `Cambió la presentación de ${changed.join(', ')}. Revisa las cantidades y vuelve a registrar.`,
    )
    return false
  }

  const submit = async () => {
    if (isSubmittingRef.current) return
    const posted = store.getDraft()
    const errors = validateDraft(posted, todayInColombia())
    // An unconfirmed purchase is looked up even if the draft aged since.
    if (hasErrors(errors) && !posted.unconfirmed) {
      onErrors(errors)
      return
    }

    isSubmittingRef.current = true
    setIsSubmitting(true)
    setNotice(null)
    onErrors(NO_ERRORS)
    try {
      if (posted.unconfirmed) {
        const lookup = await lookUpSubmission(() => getPurchase(posted.id))
        if (lookup.kind === 'found') {
          resolveExisting(posted, lookup.purchase)
          return
        }
        if (lookup.kind === 'unreachable') {
          // Still unconfirmed, whatever the reason the lookup failed.
          if (getCatalogErrorStatus(lookup.error) === 401) {
            checkError(lookup.error)
          }
          return
        }
        setUnconfirmed(false)
        if (hasErrors(errors)) {
          onErrors(errors)
          return
        }
      }
      if (!(await presentationsUnchanged(posted))) return
      // Saved before the request, so a reload mid-flight still checks first.
      setUnconfirmed(true)
      const created = await createPurchase(buildPurchaseBody(posted))
      succeed(created.id)
    } catch (err) {
      await handleFailure(err, posted)
    } finally {
      isSubmittingRef.current = false
      if (mounted.current) setIsSubmitting(false)
    }
  }

  /**
   * Before discarding an unconfirmed draft. A purchase that did post is opened;
   * otherwise the answer says how safe discarding is.
   */
  const checkUnconfirmed = async () => {
    if (isSubmittingRef.current) return null
    isSubmittingRef.current = true
    setIsChecking(true)
    try {
      const { id } = store.getDraft()
      const lookup = await lookUpSubmission(() => getPurchase(id))
      if (lookup.kind === 'found') {
        openPurchase(id)
        showSuccess('La compra sí había quedado registrada')
      } else if (lookup.kind === 'absent') {
        setUnconfirmed(false)
      } else if (getCatalogErrorStatus(lookup.error) === 401) {
        checkError(lookup.error)
      }
      return lookup.kind
    } finally {
      isSubmittingRef.current = false
      if (mounted.current) setIsChecking(false)
    }
  }

  /** As of now, for events that arrive before the next render. */
  const isBusy = () => isSubmittingRef.current

  return {
    submit,
    checkUnconfirmed,
    isBusy,
    isSubmitting,
    isChecking,
    notice,
    setNotice,
  }
}
