import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  buildPurchaseBody,
  type DraftLine,
  draftTotals,
  emptyDraft,
  formatNit,
  hasUnsavedData,
  hasWrongCheckDigit,
  incrementQuantity,
  isTaxOverride,
  loadDraft,
  lineFromProduct,
  lookUpSubmission,
  matchesPurchase,
  MAX_LINES,
  normalizeLotCode,
  normalizeNit,
  planProductLink,
  purchaseRefusal,
  type PurchaseDraft,
  saveDraft,
  splitLotLine,
  syncConversionFactors,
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

describe('syncConversionFactors', () => {
  const catalog = (factor: string, id = 'pr1') =>
    new Map([
      [
        'p1',
        { presentations: [{ id, name: 'Caja', conversion_factor: factor }] },
      ],
    ]) as unknown as Parameters<typeof syncConversionFactors>[1]

  it('keeps the draft when the factor is the same number', () => {
    const current = draft()
    const result = syncConversionFactors(current, catalog('100'))
    expect(result.changed).toEqual([])
    expect(result.draft).toBe(current)
  })

  it('takes the new factor, names the product once, and keeps the id', () => {
    const current = draft({ lines: [line(), line({ key: 'b' })] })
    const result = syncConversionFactors(current, catalog('120.000'))
    expect(result.changed).toEqual(['Acetaminofén'])
    expect(result.draft.id).toBe(current.id)
    expect(result.draft.lines.map((l) => l.conversionFactor)).toEqual([
      '120.000',
      '120.000',
    ])
    expect(result.draft.lines[0].quantity).toBe('2')
    expect(current.lines[0].conversionFactor).toBe('100.000')
  })

  it('leaves a missing presentation for the server to reject', () => {
    expect(
      syncConversionFactors(draft(), catalog('5.000', 'other')).changed,
    ).toEqual([])
  })
})

describe('unconfirmed draft', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('survives a reload, even when emptied', () => {
    const stored = new Map<string, string>()
    vi.stubGlobal('sessionStorage', {
      getItem: (key: string) => stored.get(key) ?? null,
      setItem: (key: string, value: string) => stored.set(key, value),
    })
    const emptied = draft({
      unconfirmed: true,
      supplierId: '',
      invoiceNumber: '',
      lines: [],
    })
    expect(hasUnsavedData(emptied)).toBe(true)
    expect(hasUnsavedData({ ...emptied, unconfirmed: false })).toBe(false)
    saveDraft('k', emptied)
    expect(loadDraft('k')?.unconfirmed).toBe(true)
  })

  it('is confirmed when the purchase is found', async () => {
    await expect(lookUpSubmission(async () => 'purchase')).resolves.toEqual({
      kind: 'found',
      purchase: 'purchase',
    })
  })

  it('is safe to discard only on a 404', async () => {
    const fail = (error: unknown) =>
      lookUpSubmission(() => Promise.reject(error))
    await expect(fail({ statusCode: 404 })).resolves.toEqual({ kind: 'absent' })
    for (const error of [
      { statusCode: 401 },
      { statusCode: 500 },
      new TypeError('Failed to fetch'),
    ]) {
      await expect(fail(error)).resolves.toEqual({
        kind: 'unreachable',
        error,
      })
    }
  })
})

describe('/compras/nueva?producto=', () => {
  const draft = (patch: Partial<PurchaseDraft> = {}): PurchaseDraft => ({
    ...emptyDraft(TODAY),
    lines: [line()],
    ...patch,
  })

  it('leaves an unconfirmed draft alone, even for a product it holds', () => {
    expect(planProductLink(draft({ unconfirmed: true }), 'p1')).toBe(
      'unconfirmed',
    )
    expect(planProductLink(draft({ unconfirmed: true }), 'p2')).toBe(
      'unconfirmed',
    )
  })

  it('never duplicates a product and respects the line limit', () => {
    expect(planProductLink(draft(), 'p1')).toBe('duplicate')
    expect(planProductLink(draft(), 'p2')).toBe('append')
    const full = draft({ lines: Array.from({ length: MAX_LINES }, () => line()) })
    expect(planProductLink(full, 'p2')).toBe('full')
  })

  const presentation = (
    id: string,
    conversion_factor: string,
    is_active = true,
  ) => ({
    id,
    name: id,
    conversion_factor,
    is_active,
    tax_type: 'iva_19' as const,
    tax_rate: '19.00',
  })
  const product = (presentations: ReturnType<typeof presentation>[]) =>
    ({
      id: 'p2',
      name: 'Gaseosa',
      base_unit: 'unit',
      requires_lot: false,
      is_active: true,
      presentations,
    }) as unknown as Parameters<typeof lineFromProduct>[0]

  it('uses the largest active presentation', () => {
    const found = lineFromProduct(
      product([
        presentation('unidad', '1.000'),
        presentation('paca', '24.000', false),
        presentation('six', '6.000'),
      ]),
    )
    expect(found).toMatchObject({
      productId: 'p2',
      presentationId: 'six',
      conversionFactor: '6.000',
      quantity: '',
      cost: '',
    })
  })

  it('adds nothing when no presentation is active', () => {
    expect(
      lineFromProduct(product([presentation('unidad', '1.000', false)])),
    ).toBeNull()
  })
})

describe('a product that cannot be bought', () => {
  it('says it is inactive before looking at presentations', () => {
    expect(purchaseRefusal({ name: 'Jarabe', is_active: false })).toBe(
      'Jarabe está inactivo y no se puede incluir en una compra.',
    )
  })

  it('otherwise blames the missing presentation', () => {
    expect(purchaseRefusal({ name: 'Jarabe', is_active: true })).toBe(
      'Jarabe no tiene una presentación activa para comprar.',
    )
  })
})

describe('splitLotLine ("Es otro lote")', () => {
  const scanned = lotLine({
    key: 'a',
    quantity: '3',
    cost: '8400',
    includesTax: true,
  })
  const split = (previousQuantity: string, quantity = '3') =>
    splitLotLine([{ ...scanned, quantity }, lotLine({ key: 'z' })], {
      lineKey: 'a',
      previousQuantity,
    })!

  it('moves the scanned unit to a new line right below, lot to be typed', () => {
    const { lines, added } = split('2')
    expect(lines.map((l) => l.key)).toEqual(['a', added.key, 'z'])
    expect(lines[0]).toMatchObject({
      quantity: '2',
      lotCode: scanned.lotCode,
      expiresOn: scanned.expiresOn,
    })
    expect(added).toMatchObject({
      presentationId: scanned.presentationId,
      cost: '8400',
      includesTax: true,
      taxType: scanned.taxType,
      quantity: '1',
      lotCode: '',
      expiresOn: '',
    })
  })

  it('restores the quantity exactly as it was typed', () => {
    expect(split('2,5', '3,5').lines[0].quantity).toBe('2,5')
  })

  it('leaves no quantity, never 0, when there was none', () => {
    expect(split('', '1').lines[0].quantity).toBe('')
    expect(split('0', '1').lines[0].quantity).toBe('')
  })

  it('does nothing once the line is gone', () => {
    expect(
      splitLotLine([], { lineKey: 'a', previousQuantity: '1' }),
    ).toBeNull()
  })
})
