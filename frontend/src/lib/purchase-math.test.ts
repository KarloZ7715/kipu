import { describe, expect, it } from 'vitest'
import {
  formatCop,
  formatCopBigInt,
  mulDivHalfUp,
  parseCopInputToCents,
} from '@/lib/money'
import {
  computeLine,
  type LineInput,
  MAX_MONEY_CENTS,
  sumLines,
} from '@/lib/purchase-math'

const line = (input: Partial<LineInput>): LineInput => ({
  qtyMilli: 1_000n,
  factorMilli: 1_000n,
  unitCostCents: 0n,
  rateBps: 0n,
  includesTax: false,
  ...input,
})

function amounts(input: Partial<LineInput>) {
  const result = computeLine(line(input))
  if ('error' in result) throw new Error(result.error)
  return result
}

describe('mulDivHalfUp', () => {
  it('rounds halves up like the Go implementation', () => {
    expect(mulDivHalfUp(1n, 1n, 2n)).toBe(1n)
    expect(mulDivHalfUp(1n, 1n, 3n)).toBe(0n)
    expect(mulDivHalfUp(2n, 1n, 3n)).toBe(1n)
    expect(mulDivHalfUp(5n, 500n, 1_000n)).toBe(3n)
  })
})

describe('computeLine', () => {
  it('matches the design sample invoice', () => {
    const boxes = amounts({
      qtyMilli: 12_000n,
      factorMilli: 100_000n,
      unitCostCents: 840_000n,
    })
    const packs = amounts({
      qtyMilli: 3_000n,
      factorMilli: 24_000n,
      unitCostCents: 5_280_000n,
      rateBps: 1_900n,
    })
    const coffee = amounts({
      qtyMilli: 7_000n,
      unitCostCents: 1_399_000n,
      rateBps: 500n,
      includesTax: true,
    })
    const cheese = amounts({ qtyMilli: 4_500n, unitCostCents: 1_725_000n })

    expect(coffee.baseCents).toBe(9_326_667n)
    expect(coffee.taxCents).toBe(466_333n)
    expect(packs.taxCents).toBe(3_009_600n)
    expect(boxes.baseQtyMilli).toBe(1_200_000n)

    const totals = sumLines([
      { taxType: 'excluido', ...boxes },
      { taxType: 'iva_19', ...packs },
      { taxType: 'iva_5', ...coffee },
      { taxType: 'excluido', ...cheese },
    ])
    expect(totals.totalCents).toBe(46_485_100n)
    expect(totals.subtotalCents).toBe(43_009_167n)
    expect(totals.ivaCents).toBe(3_475_933n)
    expect(totals.incCents).toBe(0n)
  })

  it('keeps exempt lines untaxed and ignores includesTax', () => {
    const result = amounts({ unitCostCents: 10_000n, includesTax: true })
    expect([result.baseCents, result.taxCents, result.totalCents]).toEqual([
      10_000n,
      0n,
      10_000n,
    ])
  })

  it('adds INC on top and reports it apart from IVA', () => {
    const inc = amounts({ unitCostCents: 10_000n, rateBps: 800n })
    const iva = amounts({ unitCostCents: 10_000n, rateBps: 1_900n })
    expect(inc.totalCents).toBe(10_800n)
    expect(
      sumLines([
        { taxType: 'inc', ...inc },
        { taxType: 'iva_19', ...iva },
      ]),
    ).toEqual({
      subtotalCents: 20_000n,
      ivaCents: 1_900n,
      incCents: 800n,
      totalCents: 22_700n,
    })
  })

  it('rounds the gross before the tax', () => {
    // 1.5 x 0.03 = 0.045 -> 0.05, then 19% of 0.05 -> 0.01.
    const result = amounts({
      qtyMilli: 1_500n,
      unitCostCents: 3n,
      rateBps: 1_900n,
    })
    expect([result.baseCents, result.taxCents]).toEqual([5n, 1n])
  })

  it('accepts free goods', () => {
    expect(amounts({ rateBps: 1_900n }).totalCents).toBe(0n)
  })

  it('rejects a quantity that does not convert to base units exactly', () => {
    expect(computeLine(line({ qtyMilli: 1n, factorMilli: 500n }))).toEqual({
      ok: false,
      error: 'indivisible',
    })
  })

  it('rejects totals above the safe integer limit', () => {
    expect(
      computeLine(
        line({ qtyMilli: 2_000n, unitCostCents: MAX_MONEY_CENTS }),
      ),
    ).toEqual({ ok: false, error: 'out_of_range' })
  })

  it('stays exact above the safe integer limit', () => {
    const totals = sumLines(
      [1, 2].map(() => ({
        taxType: 'excluido' as const,
        ...amounts({ unitCostCents: MAX_MONEY_CENTS }),
      })),
    )
    expect(totals.totalCents).toBe(18_014_398_509_481_982n)
    expect(formatCopBigInt(totals.totalCents)).toBe(
      '$ 180.143.985.094.819,82',
    )
    expect(formatCop(Number.MAX_SAFE_INTEGER + 2)).toBe('$ 0')
  })
})

describe('parseCopInputToCents', () => {
  it.each([
    ['0', 0],
    ['$ 1.850', 185_000],
    ['$12500', 1_250_000],
    ['  1850,50 ', 185_050],
    ['52.800', 5_280_000],
    ['12.500,25', 1_250_025],
    ['$\u00a01.000.000', 100_000_000],
  ])('reads %j', (raw, cents) => {
    expect(parseCopInputToCents(raw)).toBe(cents)
  })

  it.each([
    '',
    '$',
    '0.500',
    '00.500',
    '12.50',
    '1$2',
    '$$5',
    '5$',
    '5 00',
    '1 .000',
    '-500',
    '$-500',
    '+500',
    '1,234',
    '1,2,3',
    '1e3',
    '\u202e500',
    '5\u200b00',
    '\ufeff500',
    '50\u00000',
  ])('rejects %j', (raw) => {
    expect(parseCopInputToCents(raw)).toBeNull()
  })
})
