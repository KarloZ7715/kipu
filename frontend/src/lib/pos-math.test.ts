import { describe, expect, it } from 'vitest'
// Raw, so that a build without the backend directory still type-checks.
import sharedCases from '../../../backend/internal/pos/testdata/pricing_cases.json?raw'
import { calculateTaxBreakdown, type TaxType } from '@/lib/money'
import {
  calculateSale,
  type LineInput,
  PosMathError,
  roundCash50Delta,
  salePercentCents,
  type TaxRegime,
  withinDiscountLimit,
} from '@/lib/pos-math'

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

// The same table runs against the backend, in
// backend/internal/pos/shared_cases_test.go. Amounts are strings because some
// do not fit in a JavaScript number.
type SharedLine = {
  qty_milli: string
  unit_price_cents: string
  tax_type: TaxType
  tax_rate_bps: string
  price_includes_tax: boolean
  discount_cents: string
}
type SharedCases = {
  sales: {
    name: string
    regime: TaxRegime
    lines: SharedLine[]
    sale_discount_cents: string
    want?: {
      subtotal_cents: string
      tax_total_cents: string
      total_cents: string
      lines: {
        tax_rate_bps: string
        gross_cents: string
        sale_discount_cents: string
        tax_base_cents: string
        tax_amount_cents: string
        line_total_cents: string
      }[]
    }
    want_error?: PosMathError['code']
  }[]
  sale_percentages: {
    name: string
    lines: SharedLine[]
    percent_bps: string
    want_cents?: string
    want_error?: PosMathError['code']
  }[]
  discount_limits: {
    name: string
    lines: SharedLine[]
    sale_discount_cents: string
    limit_bps: string
    want: boolean
  }[]
  cash_rounding: { amount_cents: string; want_delta_cents: string }[]
}

const shared = JSON.parse(sharedCases) as SharedCases
const inputs = (lines: SharedLine[]) =>
  lines.map((l) =>
    line(
      BigInt(l.qty_milli),
      BigInt(l.unit_price_cents),
      l.tax_type,
      BigInt(l.tax_rate_bps),
      l.price_includes_tax,
      BigInt(l.discount_cents),
    ),
  )

describe('cases shared with the backend', () => {
  it.each(shared.sales)('sale: $name', (c) => {
    const calculate = () =>
      calculateSale(c.regime, inputs(c.lines), BigInt(c.sale_discount_cents))
    if (!c.want) {
      expect(calculate).toThrow(new PosMathError(c.want_error!))
      return
    }
    const got = calculate()
    expect({
      subtotal_cents: String(got.subtotalCents),
      tax_total_cents: String(got.taxTotalCents),
      total_cents: String(got.totalCents),
      lines: got.lines.map((l) => ({
        tax_rate_bps: String(l.taxRateBps),
        gross_cents: String(l.grossCents),
        sale_discount_cents: String(l.saleDiscountCents),
        tax_base_cents: String(l.taxBaseCents),
        tax_amount_cents: String(l.taxAmountCents),
        line_total_cents: String(l.lineTotalCents),
      })),
    }).toEqual(c.want)
    expect(got.lines.map((l) => l.taxType)).toEqual(
      c.lines.map((l) => l.tax_type),
    )
  })

  it.each(shared.sale_percentages)('percentage: $name', (c) => {
    const calculate = () =>
      salePercentCents(inputs(c.lines), BigInt(c.percent_bps))
    if (c.want_error) {
      expect(calculate).toThrow(new PosMathError(c.want_error))
    } else expect(String(calculate())).toBe(c.want_cents)
  })

  it.each(shared.discount_limits)('discount limit: $name', (c) => {
    const lines = inputs(c.lines)
    const totals = calculateSale(
      'no_responsable',
      lines,
      BigInt(c.sale_discount_cents),
    )
    expect(withinDiscountLimit(lines, totals, BigInt(c.limit_bps))).toBe(c.want)
  })

  it.each(shared.cash_rounding)('cash: $amount_cents', (c) => {
    expect(String(roundCash50Delta(BigInt(c.amount_cents)))).toBe(
      c.want_delta_cents,
    )
  })

  // What the catalog shows while a price is typed.
  const oneUnit = shared.sales.filter(
    (c) =>
      c.want &&
      c.regime === 'responsable_iva' &&
      c.lines.length === 1 &&
      c.lines[0].qty_milli === '1000' &&
      c.lines[0].discount_cents === '0' &&
      Number.isSafeInteger(Number(c.lines[0].unit_price_cents)),
  )
  it('has prices of one unit to compare with the catalog', () => {
    expect(oneUnit.length).toBeGreaterThan(3)
  })
  it.each(oneUnit)('catalog price: $name', (c) => {
    const [l] = c.lines
    expect(
      calculateTaxBreakdown(
        Number(l.unit_price_cents),
        l.tax_type,
        (Number(l.tax_rate_bps) / 100).toFixed(2),
        l.price_includes_tax,
      ),
    ).toEqual({
      baseCents: Number(c.want!.lines[0].tax_base_cents),
      taxCents: Number(c.want!.lines[0].tax_amount_cents),
      totalCents: Number(c.want!.lines[0].line_total_cents),
      effectiveRateBps: Number(c.want!.lines[0].tax_rate_bps),
    })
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
