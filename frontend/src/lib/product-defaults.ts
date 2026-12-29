import type { BaseUnit, TaxType } from '@/lib/money'

/** What the "new product" form starts with. */
export type CreateDefaults = {
  categoryId: string | null
  baseUnit: BaseUnit
  taxType: TaxType
  taxRate: string
  priceIncludesTax: boolean
}

export const INITIAL_CREATE_DEFAULTS: CreateDefaults = {
  categoryId: null,
  baseUnit: 'unit',
  taxType: 'excluido',
  taxRate: '0.00',
  priceIncludesTax: true,
}

/**
 * Keeps the category and tax of the product just created, but not its base
 * unit: a silently inherited "kg" locks once the product has a presentation.
 */
export function nextCreateDefaults(created: CreateDefaults): CreateDefaults {
  return { ...created, baseUnit: INITIAL_CREATE_DEFAULTS.baseUnit }
}
