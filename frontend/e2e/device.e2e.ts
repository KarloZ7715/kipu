import type { Page } from '@playwright/test'
import {
  BUSINESS,
  CASHIER,
  CASHIER_PIN,
  expect,
  OWNER,
  PASSWORD,
  test,
} from './business.ts'
import { quantityOf, scan } from './pos.ts'

const DEVICE = 'PC Mostrador 1'

const userMenu = (page: Page, name: string) =>
  page.getByRole('button', { name: new RegExp(name) })

/** Takes the cashier from the lock screen into the point of sale. */
async function enterWithPin(page: Page) {
  await expect(page.getByRole('heading', { name: BUSINESS })).toBeVisible()
  await expect(page.getByText(`${DEVICE} · Caja autorizada`)).toBeVisible()
  await expect(page.getByRole('radio', { name: CASHIER })).toBeChecked()
  await page.getByLabel('PIN', { exact: true }).fill(CASHIER_PIN)
  await page.getByRole('button', { name: 'Entrar', exact: true }).click()
  await expect(page).toHaveURL(/\/vender$/)
}

test('a cashier enters with a PIN on an authorized device until it is revoked', async ({
  page,
  business,
  browser,
}) => {
  const soap = await business.addProduct(
    'Jabón',
    { sale_price_cents: 595_000, tax_type: 'iva_19', tax_rate: '19' },
    '10',
  )
  await business.addCashier()
  await business.addRegister('CAJA-2')
  const { items } = await business.registers()
  const [first, linked] = [...items].sort((a, b) =>
    a.code === 'CAJA-2' ? 1 : b.code === 'CAJA-2' ? -1 : 0,
  )
  // The shift of the other register is the only one open.
  await business.send('POST', `/cash-registers/${first.id}/sessions`, {
    opening_cash_cents: 0,
  })

  await page.goto('/negocio/equipos')
  await expect(
    page.getByRole('heading', { name: 'Aún no hay equipos autorizados' }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Autorizar este equipo' }).click()
  const authorize = page.getByRole('dialog', {
    name: 'Autorizar este equipo como caja',
  })
  await authorize.getByLabel('Nombre del equipo').fill(DEVICE)
  await authorize.getByLabel('Caja (opcional)').click()
  await page
    .getByRole('option', { name: `${linked.code} · ${linked.name}` })
    .click()
  await authorize.getByRole('button', { name: 'Autorizar equipo' }).click()
  await page
    .getByRole('dialog', { name: 'Este equipo quedó autorizado' })
    .getByRole('button', { name: 'Bloquear caja' })
    .click()
  await expect(page).toHaveURL(/\/login$/)

  await enterWithPin(page)
  // The register of this device is closed: the open one is not entered alone.
  await expect(
    page.getByText(
      `${first.code} está abierta, pero este equipo usa ${linked.code}.`,
    ),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Usar otra caja abierta' }).click()
  await expect(page.getByText(/^Catálogo de las? /)).toBeVisible()
  await scan(page, soap)
  await expect(quantityOf(page, 'Jabón')).toHaveValue('1')

  // A PIN typed as fast as a scanner types is not read as a barcode.
  await userMenu(page, CASHIER).click()
  await page.getByRole('button', { name: 'Cambiar cajero' }).click()
  const change = page.getByRole('dialog', { name: 'Cambiar cajero' })
  await expect(change.getByLabel('PIN', { exact: true })).toBeFocused()
  await page.keyboard.type(`${CASHIER_PIN}\n`)
  await expect(change).toBeHidden()
  await expect(page.getByText(/no encontrado/)).toBeHidden()

  // Locking the register keeps the sale that was not charged.
  await userMenu(page, CASHIER).click()
  await page.getByRole('button', { name: 'Bloquear caja' }).click()
  await enterWithPin(page)
  await page.getByRole('button', { name: 'Usar otra caja abierta' }).click()
  await expect(quantityOf(page, 'Jabón')).toHaveValue('1')

  const owner = await browser.newContext()
  await business.logIn(owner.request)
  const admin = await owner.newPage()
  await admin.goto('/negocio/equipos')
  await admin.getByRole('button', { name: `Revocar ${DEVICE}` }).click()
  await admin
    .getByRole('alertdialog', { name: `¿Revocar ${DEVICE}?` })
    .getByRole('button', { name: 'Revocar', exact: true })
    .click()
  await expect(
    admin.getByRole('button', { name: 'Equipos revocados (1)' }),
  ).toBeVisible()
  await owner.close()

  await page.getByRole('link', { name: 'Caja', exact: true }).click()
  await expect(page).toHaveURL(/\/login$/)
  await expect(
    page.getByText('Este equipo ya no está autorizado como caja.', {
      exact: false,
    }),
  ).toBeVisible()
  await expect(page.getByLabel('Correo electrónico')).toBeVisible()
  // The session ended on its own, so the sale is still on the device.
  const held = await page.evaluate(() =>
    Object.keys(localStorage).filter((key) => key.startsWith('kipu:pos:cart:')),
  )
  expect(held.length).toBeGreaterThan(0)

  // What the revoked session failed to load does not end the next one.
  await page.getByLabel('Correo electrónico').fill(business.email)
  await page.getByLabel('Contraseña', { exact: true }).fill(PASSWORD)
  await page.getByRole('button', { name: 'Iniciar sesión' }).click()
  await expect(page).toHaveURL(/\/vender$/)
  await page.getByRole('link', { name: 'Caja', exact: true }).click()
  await expect(page).toHaveURL(/\/caja/)
  await page.waitForLoadState('networkidle')
  await expect(page).toHaveURL(/\/caja/)
  await expect(userMenu(page, OWNER)).toBeVisible()
})

test('the cashier chosen on the lock screen stays in view among many', async ({
  page,
  business,
}) => {
  const last = 'Zoraida Castañeda Villavicencio'
  for (const name of [
    'Andrés Mejía',
    'Carlos Ruiz',
    'Juliana Ríos',
    CASHIER,
    'María Fernanda Rodríguez de la Espriella',
    last,
  ]) {
    await business.addCashier(name)
  }
  await business.send('POST', '/devices', { name: DEVICE })
  await business.send('POST', '/auth/logout')
  await page.setViewportSize({ width: 360, height: 740 })

  const chip = (name: string) => page.locator('label', { hasText: name })
  const enter = page.getByRole('button', { name: 'Entrar', exact: true })
  await page.goto('/login')
  await chip(last).click()
  await page.getByLabel('PIN', { exact: true }).fill(CASHIER_PIN)
  await enter.click()
  await expect(page).toHaveURL(/\/vender$/)

  await userMenu(page, last).click()
  await page.getByRole('button', { name: 'Bloquear caja' }).click()
  await expect(page.getByRole('radio', { name: last })).toBeChecked()
  await expect(chip(last)).toBeInViewport({ ratio: 1 })

  // The arrow keys keep the choice in view too.
  await page.getByRole('radio', { name: last }).focus()
  await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('radio', { name: 'Andrés Mejía' })).toBeChecked()
  await expect(chip('Andrés Mejía')).toBeInViewport({ ratio: 1 })
  await page.keyboard.press('ArrowUp')
  await expect(page.getByRole('radio', { name: last })).toBeChecked()
  await expect(chip(last)).toBeInViewport({ ratio: 1 })
})

test('an owner authorizes this computer from the menu and takes it back', async ({
  page,
  business,
}) => {
  await business.addCashier()
  await page.goto('/caja/ventas')
  await userMenu(page, OWNER).click()
  await expect(
    page.getByRole('button', { name: 'Cerrar sesión' }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Autorizar este equipo' }).click()
  const authorize = page.getByRole('dialog', {
    name: 'Autorizar este equipo como caja',
  })
  await authorize.getByLabel('Nombre del equipo').fill(DEVICE)
  await authorize.getByRole('button', { name: 'Autorizar equipo' }).click()
  await page.getByRole('button', { name: 'Seguir aquí' }).click()
  await expect(page).toHaveURL(/\/negocio\/equipos$/)
  await expect(page.getByText('Este equipo', { exact: true })).toBeVisible()
  await expect(
    page.getByText('Sin caja asociada · Sin usar todavía'),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Autorizar este equipo' }),
  ).toBeHidden()

  await userMenu(page, OWNER).click()
  await expect(
    page.getByRole('button', { name: 'Bloquear caja' }),
  ).toBeVisible()
  await page.keyboard.press('Escape')

  await page.getByRole('button', { name: `Desautorizar ${DEVICE}` }).click()
  await page
    .getByRole('alertdialog', { name: '¿Desautorizar este equipo?' })
    .getByRole('button', { name: 'Desautorizar', exact: true })
    .click()
  await expect(
    page.getByRole('heading', { name: 'Aún no hay equipos autorizados' }),
  ).toBeVisible()
  // The session goes on, on a computer that is no longer trusted.
  await userMenu(page, OWNER).click()
  await page.getByRole('button', { name: 'Cerrar sesión' }).click()
  await expect(page).toHaveURL(/\/login$/)
  await expect(page.getByLabel('Correo electrónico')).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Volver a entrar con PIN' }),
  ).toBeHidden()
})
