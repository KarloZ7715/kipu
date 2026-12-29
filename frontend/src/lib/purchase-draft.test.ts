import { describe, expect, it } from 'vitest'
import {
  buildPurchaseBody,
  type DraftLine,
  draftTotals,
  formatNit,
  hasWrongCheckDigit,
  incrementQuantity,
  isTaxOverride,
  matchesPurchase,
  normalizeLotCode,
  normalizeNit,
  type PurchaseDraft,
  validateDraft,
} from '@/lib/purchase-draft'

const TODAY = '2026-12-28'

const line = (patch: Partial<DraftLine> = {}): DraftLine => ({
  key: 'a',
  productId: 'p1',
  productName: 'Acetaminofén',
  baseUnit: 'unit',
  requiresLot: false,
  presentationId: 'pr1',
  presentationName: 'Caja ×100',
  conversionFactor: '100.000',
  quantity: '2',
  cost: '8.400',
  taxType: 'excluido',
  taxRate: '0.00',
  includesTax: null,
  lotCode: '',
  expiresOn: '',
  ...patch,
})

const lotLine = (patch: Partial<DraftLine> = {}) =>
  line({
    requiresLot: true,
    lotCode: 'ab 12',
    expiresOn: '2027-01-31',
    ...patch,
  })

const draft = (patch: Partial<PurchaseDraft> = {}): PurchaseDraft => ({
  id: '5f0c2a52-0000-4000-8000-000000000001',
  supplierId: 's1',
  supplierName: 'Mayorista',
  invoiceNumber: ' FV-10 ',
  purchasedOn: TODAY,
  costsIncludeTax: false,
  unconfirmed: false,
  lines: [line()],
  ...patch,
})

describe('normalizeLotCode', () => {
  it('uppercases and collapses whitespace', () => {
    expect(normalizeLotCode('  ab   12-c ')).toBe('AB 12-C')
  })

  it('rejects empty, long, and punctuation-edged codes', () => {
    expect(normalizeLotCode('   ')).toBeNull()
    expect(normalizeLotCode('A'.repeat(41))).toBeNull()
    expect(normalizeLotCode('A'.repeat(40))).toHaveLength(40)
    expect(normalizeLotCode('-AB')).toBeNull()
  })
})

describe('incrementQuantity', () => {
  it('adds one without floats', () => {
    expect(incrementQuantity('')).toBe('1')
    expect(incrementQuantity('2')).toBe('3')
    expect(incrementQuantity('4,5')).toBe('5,5')
  })
})

describe('NIT', () => {
  it('formats and normalizes', () => {
    expect(formatNit('900418732-3')).toBe('900.418.732-3')
    expect(normalizeNit('900.418.732 - 3')).toBe('900418732-3')
    expect(formatNit('ABC')).toBe('ABC')
  })

  it('checks the DIAN mod-11 digit only when one is written', () => {
    // 800197268-4 is the DIAN's own NIT.
    expect(hasWrongCheckDigit('800.197.268-4')).toBe(false)
    expect(hasWrongCheckDigit('800197268-5')).toBe(true)
    expect(hasWrongCheckDigit('800197268')).toBe(false)
  })
})

describe('validateDraft', () => {
  it('accepts a complete draft, including free goods and expiry today', () => {
    const result = validateDraft(
      draft({
        lines: [
          line({ cost: '0' }),
          lotLine({ key: 'b', expiresOn: TODAY }),
        ],
      }),
      TODAY,
    )
    expect(result).toEqual({ header: {}, lines: {} })
  })

  it('requires supplier, a date that is not future, and lines', () => {
    const { header } = validateDraft(
      draft({ supplierId: '', purchasedOn: '2026-12-29', lines: [] }),
      TODAY,
    )
    expect(Object.keys(header).sort()).toEqual(['date', 'lines', 'supplier'])
  })

  it('requires quantity, cost, lot, and expiry', () => {
    const { lines } = validateDraft(
      draft({
        lines: [
          lotLine({ quantity: '0', cost: '', lotCode: '', expiresOn: '' }),
        ],
      }),
      TODAY,
    )
    expect(Object.keys(lines.a).sort()).toEqual([
      'cost',
      'expiresOn',
      'lotCode',
      'quantity',
    ])
  })

  it('rejects indivisible quantities and expired lots', () => {
    const { lines } = validateDraft(
      draft({
        lines: [
          line({ quantity: '0,001', conversionFactor: '0.500' }),
          lotLine({ key: 'b', expiresOn: '2026-12-27' }),
        ],
      }),
      TODAY,
    )
    expect(lines.a.quantity).toMatch('unidades exactas')
    expect(lines.b.expiresOn).toMatch('venció')
  })

  it('flags two expiry dates for one new lot, per product', () => {
    const { lines } = validateDraft(
      draft({
        lines: [
          lotLine(),
          lotLine({ key: 'b', lotCode: 'AB  12', expiresOn: '2027-02-01' }),
          lotLine({ key: 'c', productId: 'p2', expiresOn: '2027-03-01' }),
        ],
      }),
      TODAY,
    )
    expect(Object.keys(lines)).toEqual(['b'])
  })
})

describe('tax choice', () => {
  it('counts overrides only on taxed lines that differ', () => {
    expect(
      isTaxOverride({ taxType: 'iva_19', includesTax: true }, false),
    ).toBe(true)
    expect(
      isTaxOverride({ taxType: 'iva_19', includesTax: true }, true),
    ).toBe(false)
    expect(
      isTaxOverride({ taxType: 'exento', includesTax: true }, false),
    ).toBe(false)
  })

  it('applies the global choice to lines without an override', () => {
    const lines = [
      line({ quantity: '1', cost: '119', taxType: 'iva_19' }),
      line({
        key: 'b',
        quantity: '1',
        cost: '100',
        taxType: 'iva_19',
        includesTax: false,
      }),
    ]
    const totals = draftTotals(draft({ costsIncludeTax: true, lines }))
    expect(totals.subtotalCents).toBe(20_000n)
    expect(totals.totalCents).toBe(23_800n)
  })
})

describe('buildPurchaseBody', () => {
  it('sends the tax type always and the rate only for INC', () => {
    const body = buildPurchaseBody(
      draft({
        costsIncludeTax: true,
        lines: [
          lotLine({ quantity: '4,5' }),
          line({ taxType: 'inc', taxRate: '8' }),
        ],
      }),
    )
    expect(body).toEqual({
      id: '5f0c2a52-0000-4000-8000-000000000001',
      supplier_id: 's1',
      supplier_invoice_number: 'FV-10',
      purchased_on: TODAY,
      items: [
        {
          presentation_id: 'pr1',
          quantity: '4.5',
          unit_cost_cents: 840_000,
          cost_includes_tax: false,
          tax_type: 'excluido',
          lot_code: 'AB 12',
          expires_on: '2027-01-31',
        },
        {
          presentation_id: 'pr1',
          quantity: '2',
          unit_cost_cents: 840_000,
          cost_includes_tax: true,
          tax_type: 'inc',
          tax_rate: '8.00',
        },
      ],
    })
  })
})

describe('matchesPurchase', () => {
  const local = draft({ lines: [lotLine({ taxType: 'iva_19' })] })
  const posted = {
    supplier_id: 's1',
    supplier_invoice_number: 'FV-10',
    purchased_on: TODAY,
    items: [
      {
        presentation_id: 'pr1',
        conversion_factor: '100.000',
        quantity: '2.000',
        unit_cost_cents: 840_000,
        tax_type: 'iva_19',
        tax_rate: '19.00',
        cost_includes_tax: false,
        lot_code: 'AB 12',
        expires_on: '2027-01-31',
      },
    ],
  } as Parameters<typeof matchesPurchase>[1]

  it('matches the purchase the draft would post', () => {
    expect(matchesPurchase(local, posted)).toBe(true)
  })

  it.each([
    ['presentation_id', 'pr2'],
    ['conversion_factor', '10.000'],
    ['quantity', '3.000'],
    ['unit_cost_cents', 1],
    ['tax_type', 'exento'],
    ['tax_rate', '5.00'],
    ['cost_includes_tax', true],
    ['lot_code', 'ZZ'],
    ['expires_on', '2027-02-01'],
  ])('tells apart a different %s', (field, value) => {
    const other = {
      ...posted,
      items: [{ ...posted.items[0], [field]: value }],
    }
    expect(matchesPurchase(local, other)).toBe(false)
  })

  it('tells apart header changes and extra lines', () => {
    for (const patch of [
      { supplier_id: 's2' },
      { supplier_invoice_number: null },
      { purchased_on: '2026-12-01' },
      { items: [...posted.items, ...posted.items] },
    ]) {
      expect(matchesPurchase(local, { ...posted, ...patch })).toBe(false)
    }
  })
})
