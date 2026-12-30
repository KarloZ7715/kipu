import type { ReactNode } from 'react'
import { PAYMENT_LABELS } from '@/lib/cash'
import { formatCop } from '@/lib/money'
import {
  type AcceptedFiscalDocument,
  describeBuyer,
  describeQuantity,
  describeSeller,
  formatSaleTime,
  lineGrossCents,
  receiptTotals,
  type Sale,
  summarizeTaxes,
  unbroken,
} from '@/lib/receipt'
import type { ReturnStatus } from '@/lib/returns'

export type ReceiptProps = {
  sale: Sale
  /** Marks a reprint. */
  copy: boolean
  /** Marks a sale that was voided, or has returns. */
  returnStatus?: ReturnStatus
  /** Only a document that DIAN accepted; nothing issues them yet. */
  fiscalDocument?: AcceptedFiscalDocument
}

function Row({
  label,
  children,
  className = '',
}: {
  label: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <div className={`row ${className}`}>
      <span>{label}</span>
      <span>{children}</span>
    </div>
  )
}

/** The printed receipt. It uses only the classes of `receiptCss`, in lib/print-receipt. */
export function Receipt({
  sale,
  copy,
  returnStatus = 'none',
  fiscalDocument,
}: ReceiptProps) {
  const seller = describeSeller(sale.seller)
  const buyer = describeBuyer(sale)
  const totals = receiptTotals(sale)
  const taxes = summarizeTaxes(sale)
  const hasSteps = totals.discountCents > 0 || totals.addedTaxCents > 0

  return (
    <>
      <header>
        {returnStatus !== 'none' && (
          <p className="status">
            {returnStatus === 'voided' ? 'ANULADA' : 'CON DEVOLUCIONES'}
          </p>
        )}
        {copy && <p className="copy">COPIA</p>}
        <h1>{sale.seller.legal_name}</h1>
        <p>{seller.document}</p>
        <p>{seller.regime}</p>
      </header>

      <section>
        <Row label={<strong>Venta N.º {sale.sale_number}</strong>}>
          {sale.register_code}
        </Row>
        <p>{formatSaleTime(sale.occurred_at)}</p>
        <p>Cajero: {sale.cashier_name}</p>
        {buyer && <p>Cliente: {buyer}</p>}
      </section>

      <section>
        {sale.items.map((item) => (
          <div key={item.id} className="item">
            <p>{item.product_name}</p>
            <Row label={describeQuantity(item)}>
              {formatCop(lineGrossCents(item))}
            </Row>
            {item.discount_cents > 0 && (
              <Row label="Descuento">{formatCop(-item.discount_cents)}</Row>
            )}
          </div>
        ))}
      </section>

      <section>
        {hasSteps && (
          <Row label="Subtotal">{formatCop(totals.linesCents)}</Row>
        )}
        {totals.discountCents > 0 && (
          <Row label="Descuento">{formatCop(-totals.discountCents)}</Row>
        )}
        {totals.addedTaxCents > 0 && (
          <Row label="Impuestos no incluidos en el precio">
            {formatCop(totals.addedTaxCents)}
          </Row>
        )}
        <Row label="TOTAL" className="total">
          {formatCop(sale.total_cents)}
        </Row>
        {sale.cash_rounding_cents !== 0 && (
          <>
            <Row label="Redondeo a $ 50">
              {formatCop(sale.cash_rounding_cents)}
            </Row>
            <Row label={<strong>A pagar</strong>}>
              <strong>{formatCop(totals.dueCents)}</strong>
            </Row>
          </>
        )}
      </section>

      {sale.payments.length > 0 && (
        <section>
          {sale.payments.map((payment) => (
            <div key={payment.id} className="item">
              <Row label={PAYMENT_LABELS[payment.method]}>
                {formatCop(payment.amount_cents)}
              </Row>
              {payment.reference_code && <p>Ref. {payment.reference_code}</p>}
              {payment.tendered_cents !== null && (
                <Row label="Recibido">{formatCop(payment.tendered_cents)}</Row>
              )}
              {payment.change_cents !== null && (
                <Row label="Cambio">{formatCop(payment.change_cents)}</Row>
              )}
            </div>
          ))}
        </section>
      )}

      {taxes.length > 0 && (
        <section>
          {taxes.map((tax) => (
            <Row
              key={tax.label}
              label={
                tax.baseCents === null
                  ? tax.label
                  : `${tax.label} sobre ${unbroken(tax.baseCents)}`
              }
            >
              {formatCop(tax.amountCents)}
            </Row>
          ))}
        </section>
      )}

      <section className="fiscal">
        {fiscalDocument ? (
          <>
            <p>
              <strong>{fiscalDocument.title}</strong>
            </p>
            <p>{fiscalDocument.number}</p>
            <p>
              {fiscalDocument.codeLabel}: {fiscalDocument.code}
            </p>
            <img src={fiscalDocument.qr} alt="" />
          </>
        ) : (
          <p>
            Comprobante interno. No es una factura de venta ni un documento
            equivalente.
          </p>
        )}
      </section>

      {returnStatus !== 'voided' && (
        <footer>
          <p>¡Gracias por tu compra!</p>
        </footer>
      )}
    </>
  )
}
