import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { Receipt, type ReceiptProps } from '@/components/sales/receipt'
import { pageRule, receiptCss } from '@/lib/print-receipt'
import {
  describeSeller,
  lineGrossCents,
  receiptTotals,
  type Sale,
  summarizeTaxes,
} from '@/lib/receipt'

type Item = Sale['items'][number]
type Tax = Item['taxes'][number]

function tax(code: Tax['tax_code'], rate: string | null, base: number | null, amount: number): Tax {
  return {
    id: `${code}-${rate}-${amount}`,
    tax_code: code,
    rate,
    base_cents: base,
    fixed_amount_cents: rate === null ? amount : null,
    amount_cents: amount,
  }
}

function item(fields: Partial<Item>): Item {
  return {
    id: fields.product_name ?? 'item',
    line_number: 1,
    product_id: 'product',
    presentation_id: 'presentation',
    product_name: 'Acetaminofén 500 mg',
    presentation_name: 'Caja',
    conversion_factor: '1.000',
    quantity: '1.000',
    base_quantity: '1.000',
    list_price_cents: 0,
    price_includes_tax: true,
    discount_cents: 0,
    sale_discount_cents: 0,
    tax_type: 'excluido',
    tax_base_cents: 0,
    tax_amount_cents: 0,
    line_total_cents: 0,
    created_at: '2026-12-29T20:05:00Z',
    taxes: [],
    allocations: [],
    ...fields,
  }
}

// Amounts as POST /sales computes them: 10% off the soap, then $ 1.000 off the
// sale, split among the three lines.
const soap = item({
  product_name: 'Jabón',
  quantity: '2.000',
  list_price_cents: 595_000,
  tax_type: 'iva_19',
  discount_cents: 119_000,
  sale_discount_cents: 71_400,
  tax_base_cents: 840_000,
  tax_amount_cents: 159_600,
  line_total_cents: 999_600,
  taxes: [tax('iva', '19.000', 840_000, 159_600)],
})
const notebook = item({
  product_name: 'Cuaderno',
  list_price_cents: 300_000,
  price_includes_tax: false,
  tax_type: 'iva_19',
  sale_discount_cents: 20_000,
  tax_base_cents: 280_000,
  tax_amount_cents: 53_200,
  line_total_cents: 333_200,
  taxes: [tax('iva', '19.000', 280_000, 53_200)],
})
const cheese = item({
  product_name: 'Queso',
  presentation_name: 'Kilo',
  quantity: '0.375',
  list_price_cents: 344_000,
  tax_type: 'exento',
  sale_discount_cents: 8_600,
  tax_base_cents: 120_400,
  line_total_cents: 120_400,
  taxes: [tax('iva', '0.000', 120_400, 0)],
})

const sale: Sale = {
  id: 'sale',
  client_sale_id: 'client',
  sale_number: 128,
  location_id: 'location',
  register_id: 'register',
  session_id: 'session',
  fiscal_profile_id: 'profile',
  customer_id: null,
  buyer_id_type: null,
  buyer_id_number: null,
  buyer_name: null,
  buyer_email: null,
  buyer_suppressed: false,
  subtotal_cents: 1_240_400,
  tax_total_cents: 212_800,
  total_cents: 1_453_200,
  discount_cents: 100_000,
  cash_rounding_cents: 1_800,
  line_count: 3,
  occurred_at: '2026-12-30T01:05:00Z',
  received_at: '2026-12-30T01:05:00Z',
  created_by: 'user',
  authorized_by: null,
  cashier_name: 'Ana Pérez',
  register_code: 'CAJA-1',
  seller: {
    legal_name: 'Droguería <La 30> SAS',
    document_type: 'nit',
    document_number: '900123456',
    verification_digit: 8,
    tax_regime: 'responsable_iva',
    is_simple_regime: false,
  },
  items: [soap, notebook, cheese],
  payments: [
    {
      id: 'nequi',
      method: 'nequi',
      amount_cents: 1_000_000,
      tendered_cents: null,
      change_cents: null,
      reference_code: 'M123',
      created_at: '2026-12-30T01:05:00Z',
    },
    {
      id: 'cash',
      method: 'cash',
      amount_cents: 455_000,
      tendered_cents: 500_000,
      change_cents: 45_000,
      reference_code: null,
      created_at: '2026-12-30T01:05:00Z',
    },
  ],
}

/** The printed text, with one space between pieces. */
function print(props: Partial<ReceiptProps> = {}): string {
  return renderToStaticMarkup(<Receipt sale={sale} copy={false} {...props} />)
    .replace(/<[^>]+>/g, ' ')
    .replace(/\s+/g, ' ')
}

describe('receipt amounts', () => {
  it('shows each line before discounts, as quantity times price', () => {
    expect([soap, notebook, cheese].map(lineGrossCents)).toEqual([
      1_190_000, 300_000, 129_000,
    ])
  })

  it('adds up to the total of the sale', () => {
    const totals = receiptTotals(sale)
    expect(totals).toEqual({
      linesCents: 1_500_000,
      discountCents: 100_000,
      addedTaxCents: 53_200,
      dueCents: 1_455_000,
    })
    expect(
      totals.linesCents - totals.discountCents + totals.addedTaxCents,
    ).toBe(sale.total_cents)
    expect(sale.payments.reduce((sum, p) => sum + p.amount_cents, 0)).toBe(
      totals.dueCents,
    )
  })

  it('adds the taxes up by tax and rate', () => {
    const bag = item({ taxes: [tax('inc_bolsas', null, null, 7_000)] })
    expect(summarizeTaxes({ ...sale, items: [...sale.items, bag] })).toEqual([
      { label: 'IVA 19%', baseCents: 1_120_000, amountCents: 212_800 },
      { label: 'IVA 0%', baseCents: 120_400, amountCents: 0 },
      { label: 'INC bolsas', baseCents: null, amountCents: 7_000 },
    ])
  })
})

describe('Receipt', () => {
  it('prints everything about the sale', () => {
    const text = print()
    for (const expected of [
      'Droguería &lt;La 30&gt; SAS',
      'NIT 900123456-8',
      'Responsable de IVA',
      'Venta N.º 128 CAJA-1',
      '29/12/2026',
      '8:05',
      'Cajero: Ana Pérez',
      '2 Caja x $ 5.950 $ 11.900 Descuento -$ 1.190',
      '0,375 Kilo x $ 3.440 $ 1.290',
      'Subtotal $ 15.000 Descuento -$ 1.000 Impuestos no incluidos en el precio $ 532 TOTAL $ 14.532',
      'Redondeo a $ 50 $ 18 A pagar $ 14.550',
      'Nequi $ 10.000 Ref. M123',
      'Efectivo $ 4.550 Recibido $ 5.000 Cambio $ 450',
      'IVA 19% sobre $ 11.200 $ 2.128 IVA 0% sobre $ 1.204 $ 0',
    ]) {
      expect(text).toContain(expected)
    }
    expect(text).not.toContain('Cliente')
  })

  it('leaves out what does not apply', () => {
    const plain = item({
      list_price_cents: 200_000,
      tax_base_cents: 200_000,
      line_total_cents: 200_000,
    })
    const text = print({
      sale: {
        ...sale,
        items: [plain],
        total_cents: 200_000,
        discount_cents: 0,
        cash_rounding_cents: 0,
        payments: [],
        seller: { ...sale.seller, tax_regime: 'no_responsable' },
      },
    })
    expect(text).toContain('No responsable de IVA')
    expect(text).toContain('TOTAL $ 2.000')
    expect(text).not.toMatch(/Subtotal|Descuento|Redondeo|A pagar|Impuesto|sobre|Recibido/)
  })

  it('marks only a reprint as a copy', () => {
    expect(print()).not.toContain('COPIA')
    expect(print({ copy: true })).toContain('COPIA')
  })

  it('names an identified buyer', () => {
    const text = print({
      sale: {
        ...sale,
        buyer_id_type: 'cc',
        buyer_id_number: '1067890123',
        buyer_name: 'Luis Gómez',
        buyer_email: 'luis@example.com',
      },
    })
    expect(text).toContain('Cliente: Luis Gómez, CC 1067890123')
    expect(text).not.toContain('luis@example.com')
  })

  it('never looks like an invoice without an accepted document', () => {
    const text = print()
    expect(text).toContain('No es una factura de venta')
    expect(text).not.toMatch(/CUFE|CUDE|electrónic/i)
  })

  it('prints the code and the QR of an accepted document', () => {
    const fiscalDocument = {
      title: 'Factura electrónica de venta',
      number: 'SETP-990',
      codeLabel: 'CUFE',
      code: 'abc123',
      qr: 'data:image/png;base64,AAAA',
    } as const
    const text = print({ fiscalDocument })
    expect(text).toContain('Factura electrónica de venta SETP-990 CUFE: abc123')
    expect(text).not.toContain('No es una factura')
    expect(
      renderToStaticMarkup(
        <Receipt sale={sale} copy={false} fiscalDocument={fiscalDocument} />,
      ),
    ).toContain(fiscalDocument.qr)
  })
})

describe('describeSeller', () => {
  it('writes the check digit only when there is one', () => {
    const seller = { ...sale.seller, verification_digit: 0 }
    expect(describeSeller(seller).document).toBe('NIT 900123456-0')
    expect(
      describeSeller({
        ...seller,
        document_type: 'cc',
        verification_digit: null,
        is_simple_regime: true,
      }),
    ).toEqual({
      document: 'CC 900123456',
      regime: 'Responsable de IVA · Régimen simple',
    })
  })
})

describe('paper', () => {
  it('fits the length of the receipt', () => {
    // 960 px are 254 mm.
    expect(pageRule(58, 960)).toBe('@page { size: 58mm 256mm; margin: 0; }')
  })

  it('is never wider than long, which would turn the receipt around', () => {
    expect(pageRule(80, 100)).toBe('@page { size: 80mm 81mm; margin: 0; }')
  })

  it('leaves the margins that thermal heads cannot reach', () => {
    expect(receiptCss(58)).toContain('width: 58mm; padding: 2mm 5mm 4mm;')
    expect(receiptCss(80)).toContain('width: 80mm; padding: 2mm 4mm 4mm;')
  })
})

describe('a sale with returns', () => {
  const thanks = '¡Gracias por tu compra!'

  it('is stamped as voided, without thanking', () => {
    const text = print({ returnStatus: 'voided', copy: true })
    expect(text).toContain('ANULADA')
    expect(text).not.toContain(thanks)
  })

  it('says that it has partial returns', () => {
    const text = print({ returnStatus: 'partial' })
    expect(text).toContain('CON DEVOLUCIONES')
    expect(text).not.toContain('ANULADA')
    expect(text).toContain(thanks)
  })

  it('prints as usual without returns', () => {
    const text = print({ returnStatus: 'none' })
    expect(text).not.toMatch(/ANULADA|CON DEVOLUCIONES/)
    expect(text).toContain(thanks)
    expect(text).toBe(print())
  })
})
