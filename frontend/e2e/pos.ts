import { expect, type Page } from '@playwright/test'
import type { Product } from './business.ts'

/**
 * Scans a barcode. The keys arrive in one go: the app tells a scanner from a
 * person by the time between keys, which a slow machine would stretch.
 */
export async function scan(page: Page, product: Product) {
  await page.evaluate((code) => {
    for (const key of [...code, 'Enter']) {
      const target = document.activeElement ?? document.body
      target.dispatchEvent(
        new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }),
      )
    }
  }, product.barcode)
}

/** Opens the point of sale, with its catalog loaded. */
export async function openPos(page: Page) {
  await page.goto('/vender')
  await expect(page.getByText(/^Catálogo de las? /)).toBeVisible()
}

export const quantityOf = (page: Page, name: string) =>
  page.getByRole('textbox', { name: `Cantidad de ${name}` })

export async function discountLine(page: Page, name: string, percent: string) {
  await page.getByRole('button', { name: `Descuento de ${name}` }).click()
  const field = page.getByLabel('Descuento en porcentaje')
  await field.fill(percent)
  await page.getByRole('button', { name: 'Listo' }).click()
  // Shortcuts wait until the editor has closed.
  await expect(field).toHaveCount(0)
}

export const chargeButton = (page: Page) =>
  page.getByRole('button', { name: 'Confirmar cobro' })

/** The checkout, once it accepts keys: it ignores them right after opening. */
export async function openCheckout(page: Page) {
  await page.keyboard.press('F4')
  const dialog = page.getByRole('dialog', { name: 'Cobrar' })
  await expect(dialog).toBeVisible()
  return dialog
}

export const lastSale = (page: Page) =>
  page.getByRole('region', { name: 'Última venta' })

export const LOCKED = 'No sabemos si quedó cobrada. No vuelvas a cobrarle.'
