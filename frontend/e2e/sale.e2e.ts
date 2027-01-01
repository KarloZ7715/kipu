import { Business, CASHIER, expect, OWNER, OWNER_PIN, test } from './business.ts'
import {
  chargeButton,
  discountLine,
  lastSale,
  LOCKED,
  openCheckout,
  openPos,
  quantityOf,
  scan,
} from './pos.ts'

const EXCLUDED = { tax_type: 'excluido', tax_rate: '0' } as const
const IVA_19 = { tax_type: 'iva_19', tax_rate: '19' } as const

test('a cashier opens the shift, sells with a discount and two methods, and closes it', async ({
  page,
  business,
  browser,
}) => {
  const pills = await business.addProduct(
    'Acetaminofén',
    { sale_price_cents: 1_250_000, ...EXCLUDED },
    '10',
  )
  const soap = await business.addProduct(
    'Jabón',
    { sale_price_cents: 595_000, ...IVA_19 },
    '10',
  )
  await business.setOwnerPin()
  await business.switchToCashier()

  await page.goto('/vender')
  await page.getByLabel('Base inicial').fill('100.000')
  await page.getByRole('button', { name: 'Abrir turno' }).click()
  await expect(page.getByText(/^Catálogo de las? /)).toBeVisible()

  await scan(page, pills)
  await scan(page, pills)
  await scan(page, soap)
  await expect(quantityOf(page, 'Acetaminofén')).toHaveValue('2')
  await expect(quantityOf(page, 'Jabón')).toHaveValue('1')

  await discountLine(page, 'Jabón', '10')

  // 2 x $ 12.500 + $ 5.950 - 10 % = $ 30.355; the cash part rounds to $ 50.
  const checkout = await openCheckout(page)
  await expect(checkout.getByText('Total $ 30.355')).toBeVisible()
  await checkout.getByRole('button', { name: '+ Otro medio de pago' }).click()
  await checkout.getByLabel('Valor en Nequi').fill('20.000')
  await expect(checkout.getByLabel('Valor en efectivo')).toHaveValue('$ 10.350')
  await checkout.getByLabel('Recibido en efectivo').fill('20.000')
  await expect(checkout.getByText('$ 9.650')).toBeVisible()

  // The cashier may give no discount alone.
  await checkout.getByLabel('Aprueba').click()
  await page.getByRole('option', { name: OWNER }).click()
  await checkout.getByLabel('PIN de supervisor').fill(OWNER_PIN)
  await chargeButton(page).click()
  await expect(lastSale(page)).toContainText('$ 9.650')

  const { items } = await business.registers()
  const sessionId = items[0].open_session!.id
  await page.goto('/caja')
  await page.getByRole('button', { name: 'Cerrar turno' }).click()
  await page.getByLabel('Efectivo contado').fill('110.350')
  await page.getByRole('button', { name: 'Continuar' }).click()
  const closed = page.getByRole('heading', { name: 'Turno cerrado' })
  // Another click right away counts as a double click, and is ignored.
  await expect(async () => {
    if (!(await closed.isVisible())) {
      await page
        .getByRole('button', { name: 'Sí, cerrar turno' })
        .click({ timeout: 1_000 })
    }
    await expect(closed).toBeVisible({ timeout: 1_000 })
  }).toPass()
  await expect(page.getByRole('dialog')).toContainText('Nequi')

  // The owner sees that the count matches.
  const owner = await browser.newContext()
  await business.logIn(owner.request)
  const report = await owner.newPage()
  await report.goto(`/caja/turnos/${sessionId}`)
  await expect(report.getByText('Cuadra', { exact: true }).first()).toBeVisible()

  const asOwner = new Business(owner.request)
  const { items: sales } = await asOwner.sales()
  expect(sales).toHaveLength(1)
  const sale = await asOwner.sale(sales[0].id)
  expect(sale).toMatchObject({
    total_cents: 3_035_500,
    tax_total_cents: 85_500,
    cash_rounding_cents: -500,
    cashier_name: CASHIER,
    authorized_by: expect.any(String),
  })
  expect(sale.payments).toHaveLength(2)
  expect(
    sale.payments.map((p) => [p.method, p.amount_cents, p.tendered_cents]),
  ).toEqual(
    expect.arrayContaining([
      ['nequi', 2_000_000, null],
      ['cash', 1_035_000, 2_000_000],
    ]),
  )
  expect(await asOwner.stock(pills)).toBe('8.000')
  expect(await asOwner.stock(soap)).toBe('9.000')
  await owner.close()
})

test.describe('one sale only', () => {
  test('a double click charges once', async ({ page, business }) => {
    const soap = await business.addProduct(
      'Jabón',
      { sale_price_cents: 595_000, ...IVA_19 },
      '10',
    )
    await business.openShift(0)
    await openPos(page)
    let requests = 0
    await page.route('**/api/sales', async (route) => {
      if (route.request().method() === 'POST') {
        requests += 1
        // Slow enough for a second click to land while it is on its way.
        await new Promise((resolve) => setTimeout(resolve, 500))
      }
      await route.continue()
    })
    await scan(page, soap)
    await openCheckout(page)
    await chargeButton(page).dblclick()

    await expect(lastSale(page)).toBeVisible()
    expect(requests).toBe(1)
    expect((await business.sales()).total).toBe(1)
    expect(await business.stock(soap)).toBe('9.000')
  })

  test('losing the answer of a recorded sale does not charge again', async ({
    page,
    business,
  }) => {
    const soap = await business.addProduct(
      'Jabón',
      { sale_price_cents: 595_000, ...IVA_19 },
      '10',
    )
    await business.openShift(0)
    await openPos(page)
    await scan(page, soap)
    await scan(page, soap)
    await page.route(
      '**/api/sales',
      async (route) => {
        await route.fetch()
        await route.abort('connectionreset')
      },
      { times: 1 },
    )
    await openCheckout(page)
    await chargeButton(page).click()
    await expect(page.getByText(LOCKED)).toBeVisible()
    expect((await business.sales()).total).toBe(1)

    // The sale waits on this device, even if the page is closed.
    await page.reload()
    await expect(page.getByText(LOCKED)).toBeVisible()
    await expect(quantityOf(page, 'Jabón')).toHaveValue('2')
    await page.getByRole('button', { name: 'Comprobar' }).click()

    await expect(lastSale(page)).toBeVisible()
    await expect(page.getByText(LOCKED)).toBeHidden()
    expect((await business.sales()).total).toBe(1)
    expect(await business.stock(soap)).toBe('8.000')
  })

  test('a charge that never reached the server is sent when the network returns', async ({
    page,
    context,
    business,
  }) => {
    const soap = await business.addProduct(
      'Jabón',
      { sale_price_cents: 595_000, ...IVA_19 },
      '10',
    )
    await business.openShift(0)
    await openPos(page)
    await scan(page, soap)
    await page.route(
      '**/api/sales',
      async (route) => {
        await context.setOffline(true)
        await route.abort('internetdisconnected')
      },
      { times: 1 },
    )
    await openCheckout(page)
    await chargeButton(page).click()
    await expect(page.getByText(LOCKED)).toBeVisible()
    await expect(quantityOf(page, 'Jabón')).toHaveValue('1')
    const check = page.getByRole('button', { name: 'Comprobar' })
    await expect(check).toBeDisabled()

    await context.setOffline(false)
    expect((await business.sales()).total).toBe(0)
    await check.click()

    await expect(lastSale(page)).toBeVisible()
    expect((await business.sales()).total).toBe(1)
    expect(await business.stock(soap)).toBe('9.000')
  })
})

test('a full cart survives a reload', async ({ page, business }) => {
  const names = ['Acetaminofén', 'Jabón', 'Suero']
  const products = await Promise.all(
    names.map((name, i) =>
      business.addProduct(
        name,
        { sale_price_cents: (i + 1) * 100_000, ...EXCLUDED },
        '50',
      ),
    ),
  )
  await business.openShift(0)
  await openPos(page)
  for (const product of products) await scan(page, product)
  await quantityOf(page, 'Suero').fill('12')
  await discountLine(page, 'Jabón', '50')

  await page.reload()

  await expect(quantityOf(page, 'Acetaminofén')).toHaveValue('1')
  await expect(quantityOf(page, 'Jabón')).toHaveValue('1')
  await expect(quantityOf(page, 'Suero')).toHaveValue('12')
  // $ 1.000 + $ 2.000 - 50 % + 12 x $ 3.000.
  const checkout = await openCheckout(page)
  await expect(checkout.getByText('Total $ 38.000')).toBeVisible()
  await chargeButton(page).click()
  await expect(lastSale(page)).toBeVisible()
  const { items } = await business.sales()
  expect(items.map((s) => s.total_cents)).toEqual([3_800_000])
})

test('the point of sale never scrolls sideways', async ({ page, business }) => {
  await business.openShift(0)
  await openPos(page)
  for (const width of [360, 1366]) {
    await page.setViewportSize({ width, height: 768 })
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
      .toBe(width)
  }
})
