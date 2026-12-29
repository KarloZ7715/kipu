import { describe, expect, it } from 'vitest'
import { nextCreateDefaults } from '@/lib/product-defaults'

describe('nextCreateDefaults', () => {
  it('starts the product after a kg one in units, with its category and tax', () => {
    expect(
      nextCreateDefaults({
        categoryId: 'granos',
        baseUnit: 'kg',
        taxType: 'iva_5',
        taxRate: '5.00',
        priceIncludesTax: false,
      }),
    ).toEqual({
      categoryId: 'granos',
      baseUnit: 'unit',
      taxType: 'iva_5',
      taxRate: '5.00',
      priceIncludesTax: false,
    })
  })
})
