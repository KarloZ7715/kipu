import { describe, expect, it } from 'vitest'
import type { TaxType } from '@/lib/money'
import {
  calculateSale,
  type LineInput,
  PosMathError,
  roundCash50Delta,
  salePercentCents,
  splitDiscount,
  type TaxRegime,
  withinDiscountLimit,
} from '@/lib/pos-math'

const MAX = 9_223_372_036_854_775_807n

const line = (
  qtyMilli: bigint,
  unitPriceCents: bigint,
  taxType: TaxType,
  taxRateBps: bigint,
  priceIncludesTax = false,
  discountCents = 0n,
): LineInput => ({
  qtyMilli,
  unitPriceCents,
  taxType,
  taxRateBps,
  priceIncludesTax,
  discountCents,
})

// The cases of TestCalculateSale in backend/internal/pos/pricing_test.go.
describe('calculateSale', () => {
  const cases: [string, TaxRegime, LineInput[], [bigint, bigint, bigint]][] = [
    [
      'IVA 19% included',
      'responsable_iva',
      [line(1000n, 1_190_000n, 'iva_19', 1900n, true)],
      [1_000_000n, 190_000n, 1_190_000n],
    ],
    [
      'IVA 19% added',
      'responsable_iva',
      [line(3000n, 1_000_000n, 'iva_19', 1900n)],
      [3_000_000n, 570_000n, 3_570_000n],
    ],
    [
      'non-exact division',
      'responsable_iva',
      [line(1000n, 10_000n, 'iva_19', 1900n, true)],
      [8_403n, 1_597n, 10_000n],
    ],
    [
      'IVA 5%, excluido and exento',
      'responsable_iva',
      [
        line(2000n, 105_000n, 'iva_5', 500n, true),
        line(1000n, 50_000n, 'excluido', 0n, true),
        line(1000n, 80_000n, 'exento', 0n),
      ],
      [330_000n, 10_000n, 340_000n],
    ],
    [
      'fractional weight',
      'responsable_iva',
      [line(375n, 1_001n, 'iva_19', 1900n)],
      [375n, 71n, 446n],
    ],
    [
      'half-up tie',
      'responsable_iva',
      [line(500n, 101n, 'iva_5', 500n)],
      [51n, 3n, 54n],
    ],
    [
      'no_responsable keeps only INC',
      'no_responsable',
      [
        line(1000n, 1_190_000n, 'iva_19', 1900n, true),
        line(1000n, 100_000n, 'iva_5', 500n),
        line(1000n, 108_000n, 'inc', 800n, true),
      ],
      [1_390_000n, 8_000n, 1_398_000n],
    ],
    [
      'INC at 100%',
      'responsable_iva',
      [line(1000n, 10_000n, 'inc', 10_000n)],
      [10_000n, 10_000n, 20_000n],
    ],
    [
      'large wholesale line',
      'responsable_iva',
      [line(100_000_000n, 50_000_000n, 'iva_19', 1900n)],
      [5_000_000_000_000n, 950_000_000_000n, 5_950_000_000_000n],
    ],
  ]

  it.each(cases)('%s', (_name, regime, lines, [subtotal, tax, total]) => {
    const got = calculateSale(regime, lines)
    expect([got.subtotalCents, got.taxTotalCents, got.totalCents]).toEqual([
      subtotal,
      tax,
      total,
    ])
  })

  it('zeroes the IVA rate of a no_responsable line', () => {
    const got = calculateSale('no_responsable', [
      line(1000n, 1_190_000n, 'iva_19', 1900n, true),
    ])
    expect(got.lines[0]).toMatchObject({
      taxRateBps: 0n,
      taxBaseCents: 1_190_000n,
      taxAmountCents: 0n,
    })
  })

  const valid = line(1000n, 10_000n, 'excluido', 0n)
  const errors: [string, string, LineInput[], string][] = [
    ['regime', 'other', [valid], 'invalid_tax_regime'],
    ['empty', 'responsable_iva', [], 'empty_sale'],
    [
      'zero quantity',
      'responsable_iva',
      [line(0n, 10_000n, 'excluido', 0n)],
      'invalid_quantity',
    ],
    [
      'negative price',
      'responsable_iva',
      [line(1000n, -1n, 'excluido', 0n)],
      'invalid_amount',
    ],
    [
      'unknown tax',
      'responsable_iva',
      [line(1000n, 1n, 'unknown' as TaxType, 0n)],
      'invalid_tax_type',
    ],
    [
      'excluido with rate',
      'responsable_iva',
      [line(1000n, 1n, 'excluido', 500n)],
      'invalid_tax_rate',
    ],
    [
      'iva_19 wrong rate',
      'responsable_iva',
      [line(1000n, 1n, 'iva_19', 500n)],
      'invalid_tax_rate',
    ],
    [
      'inc at zero',
      'responsable_iva',
      [line(1000n, 1n, 'inc', 0n)],
      'invalid_tax_rate',
    ],
    [
      'product overflow',
      'responsable_iva',
      [line(99_999_999_999_999n, 50_000_000_000n, 'excluido', 0n)],
      'amount_overflow',
    ],
    [
      'base plus tax overflow',
      'responsable_iva',
      [line(1000n, MAX, 'iva_19', 1900n)],
      'amount_overflow',
    ],
    [
      'accumulation overflow',
      'responsable_iva',
      [
        line(1000n, MAX / 2n, 'iva_19', 1900n),
        line(1000n, MAX / 2n, 'iva_19', 1900n),
      ],
      'amount_overflow',
    ],
  ]

  it.each(errors)('rejects %s', (_name, regime, lines, code) => {
    expect(() => calculateSale(regime as TaxRegime, lines)).toThrow(
      new PosMathError(code as PosMathError['code']),
    )
  })
})

describe('discounts', () => {
  it('splits by largest remainder, ties to the earlier amount', () => {
    expect(splitDiscount(100n, [100n, 100n, 100n])).toEqual([34n, 33n, 33n])
    expect(() => splitDiscount(2n, [1n])).toThrow(PosMathError)
  })

  it('takes the sale discount off before taxes', () => {
    const got = calculateSale(
      'responsable_iva',
      [
        line(1000n, 119_000n, 'iva_19', 1900n, true, 19_000n),
        line(1000n, 100_000n, 'exento', 0n),
        line(1000n, 100_000n, 'excluido', 0n),
      ],
      30_000n,
    )
    expect(got.lines.reduce((sum, l) => sum + l.saleDiscountCents, 0n)).toBe(
      30_000n,
    )
    expect(got.totalCents).toBe(270_000n)
  })

  // TestWithinDiscountLimit in backend/internal/pos/discounts_test.go.
  const within = (lines: LineInput[], saleBps: bigint, limitBps: bigint) => {
    const discount = salePercentCents(lines, saleBps)
    const totals = calculateSale('responsable_iva', lines, discount)
    return withinDiscountLimit(lines, totals, limitBps)
  }
  const item = (price: bigint, discount = 0n) =>
    line(1000n, price, 'exento', 0n, false, discount)

  it('looks at each line, between its own discount and its share', () => {
    expect(within([item(10_000n, 1_000n)], 0n, 1_000n)).toBe(true)
    expect(within([item(10_000n, 1_001n)], 0n, 1_000n)).toBe(false)
    expect(within([item(1_000n, 1_000n), item(100_000n)], 0n, 1_000n)).toBe(
      false,
    )
    expect(within([item(10_000n)], 1_000n, 1_000n)).toBe(true)
    expect(within([item(10_000n, 1_000n)], 1_000n, 1_000n)).toBe(false)
    expect(within([item(10_000n)], 100n, 0n)).toBe(false)
  })

  it('forgives only what rounding a sale percentage adds', () => {
    expect(within([item(5n)], 1_000n, 1_000n)).toBe(true)
    expect(within([item(5n, 2n)], 0n, 1_000n)).toBe(false)
  })
})

describe('roundCash50Delta', () => {
  it.each([
    [0n, 0n],
    [-500n, 0n],
    [2_000n, 3_000n],
    [2_499n, 2_501n],
    [2_500n, 2_500n],
    [5_000n, 0n],
    [1_232_000n, -2_000n],
    [1_232_499n, -2_499n],
    [1_232_500n, 2_500n],
    [1_234_000n, 1_000n],
    [1_235_000n, 0n],
  ])('%s', (amount, want) => {
    expect(roundCash50Delta(amount)).toBe(want)
  })
})

describe('counter scenarios', () => {
  it('S1: $ 25.480 is $ 25.500 in cash, $ 24.500 back from $ 50.000', () => {
    const { totalCents } = calculateSale('responsable_iva', [
      line(2000n, 420_000n, 'excluido', 0n),
      line(1000n, 1_708_000n, 'iva_19', 1900n, true),
    ])
    expect(totalCents).toBe(2_548_000n)
    const due = totalCents + roundCash50Delta(totalCents)
    expect(due).toBe(2_550_000n)
    expect(5_000_000n - due).toBe(2_450_000n)
  })

  it('S2: $ 34.070 with $ 3.246,38 of IVA, Nequi and cash', () => {
    const got = calculateSale('responsable_iva', [
      line(1000n, 2_033_260n, 'iva_19', 1900n, true),
      line(1000n, 1_373_740n, 'excluido', 0n),
    ])
    expect(got.totalCents).toBe(3_407_000n)
    expect(got.taxTotalCents).toBe(324_638n)
    const cash = got.totalCents - 2_000_000n
    expect(cash + roundCash50Delta(cash)).toBe(1_405_000n)
  })
})
