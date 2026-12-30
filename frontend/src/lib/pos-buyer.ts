// The optional buyer of a sale. It lives only in the checkout: a held cart
// never stores it.
import type { SalePayload } from '@/lib/pos-cart-store'

export type Buyer = NonNullable<SalePayload['buyer']>

export type BuyerDraft = {
  idType: Buyer['id_type']
  idNumber: string
  name: string
  email: string
}

export const EMPTY_BUYER: BuyerDraft = {
  idType: 'cc',
  idNumber: '',
  name: '',
  email: '',
}

export const BUYER_ID_TYPES: ReadonlyArray<{
  value: Buyer['id_type']
  label: string
}> = [
  { value: 'cc', label: 'Cédula de ciudadanía' },
  { value: 'nit', label: 'NIT' },
  { value: 'ce', label: 'Cédula de extranjería' },
  { value: 'ti', label: 'Tarjeta de identidad' },
  { value: 'passport', label: 'Pasaporte' },
  { value: 'pep', label: 'PEP' },
  { value: 'ppt', label: 'PPT' },
]

export type BuyerErrors = Partial<
  Record<'idNumber' | 'name' | 'email', string>
>

/** A form left blank is a final consumer: no buyer and no errors. */
export function readBuyer(draft: BuyerDraft): {
  buyer: Buyer | undefined
  errors: BuyerErrors
} {
  const idNumber = draft.idNumber.trim()
  const name = draft.name.trim()
  const email = draft.email.trim()
  const errors: BuyerErrors = {}
  if (!idNumber && !name && !email) return { buyer: undefined, errors }
  if (!idNumber) errors.idNumber = 'Escribe el número de documento.'
  if (!name) errors.name = 'Escribe el nombre.'
  if (email && !/^[^\s@]+@[^\s@]+$/.test(email)) {
    errors.email = 'Revisa el correo.'
  }
  if (Object.keys(errors).length) return { buyer: undefined, errors }
  return {
    buyer: {
      id_type: draft.idType,
      id_number: idNumber,
      name,
      ...(email && { email }),
    },
    errors,
  }
}
