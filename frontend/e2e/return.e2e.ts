import { randomUUID } from 'node:crypto'
import { expect, test } from './business.ts'

const DAY_MS = 24 * 60 * 60 * 1000

test('part of a sale of the day before is returned from the shift open today', async ({
  page,
  business,
}) => {
  const soap = await business.addProduct(
    'Jabón',
    { sale_price_cents: 595_000, tax_type: 'iva_19', tax_rate: '19' },
    '10',
  )
  const yesterday = await business.openShift(0)
  const sale = await business.send<{ id: string }>('POST', '/sales', {
    client_sale_id: randomUUID(),
    session_id: yesterday,
    occurred_at: new Date(Date.now() - DAY_MS).toISOString(),
    items: [{ presentation_id: soap.presentationId, quantity: '3' }],
    payments: [
      { method: 'cash', amount_cents: 1_785_000, tendered_cents: 1_785_000 },
    ],
  })
  await business.send('POST', `/cash-sessions/${yesterday}/close`, {
    counted_cash_cents: 1_785_000,
  })
  const closed = await business.shiftReport(yesterday)
  const today = await business.openShift(5_000_000)
  expect(await business.stock(soap)).toBe('7.000')

  await page.goto(`/caja/ventas?venta=${sale.id}`)
  await page.getByRole('button', { name: 'Devolver' }).click()
  await page.getByLabel('Jabón', { exact: true }).fill('2')
  await page.getByLabel('Motivo').fill('Llegó dañado')
  await expect(page.getByText('$ 11.900')).toBeVisible()
  await page.getByRole('button', { name: 'Registrar devolución' }).click()
  await expect(page.getByText('Devolución registrada')).toBeVisible()

  expect(await business.stock(soap)).toBe('9.000')
  // The money leaves the drawer of today; the closed shift stays as it was.
  expect(await business.shiftReport(yesterday)).toEqual(closed)
  expect((await business.shiftReport(today)).cash).toMatchObject({
    expected_cents: 5_000_000 - 1_190_000,
    refund_cents: 1_190_000,
  })
})
