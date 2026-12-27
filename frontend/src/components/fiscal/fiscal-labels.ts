import type { FiscalProfile } from '@/providers/fiscal-provider'

type PersonType = NonNullable<FiscalProfile['person_type']>

export const PERSON_TYPE_LABELS: Record<PersonType, string> = {
  natural: 'Persona natural',
  legal: 'Persona jurídica',
}

export const TAX_REGIME_LABELS: Record<FiscalProfile['tax_regime'], string> = {
  responsable_iva: 'Responsable de IVA',
  no_responsable: 'No responsable de IVA',
}

export const OBLIGATION_LABELS: Record<
  FiscalProfile['invoicing_obligation'],
  string
> = {
  unknown: 'Sin confirmar',
  not_obligated: 'No obligado',
  voluntary: 'Facturador voluntario',
  obligated: 'Obligado',
}

export const ISSUANCE_LABELS: Record<FiscalProfile['issuance_mode'], string> = {
  internal: 'Tiquete interno de Kipu',
  external: 'Facturo con otro sistema',
  dian: 'Factura electrónica desde Kipu',
}

export const DOCUMENT_LABELS: Record<FiscalProfile['document_type'], string> = {
  nit: 'NIT',
  cc: 'Cédula de ciudadanía',
  ce: 'Cédula de extranjería',
  passport: 'Pasaporte',
  pep: 'PEP',
  ppt: 'PPT',
}

export function toOptions<T extends string>(labels: Record<T, string>) {
  return (Object.keys(labels) as T[]).map((value) => ({
    value,
    label: labels[value],
  }))
}

export function formatDocument(profile: FiscalProfile): string {
  const digit =
    profile.verification_digit === null ? '' : `-${profile.verification_digit}`
  return `${DOCUMENT_LABELS[profile.document_type]} ${profile.document_number}${digit}`
}

export function isUnconfirmed(profile: FiscalProfile): boolean {
  return (
    profile.person_type === null || profile.invoicing_obligation === 'unknown'
  )
}
