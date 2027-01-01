import { execFile } from 'node:child_process'
import { randomInt, randomUUID } from 'node:crypto'
import path from 'node:path'
import { promisify } from 'node:util'
import { type APIRequestContext, test as base, expect } from '@playwright/test'
import type { components } from '../src/api/schema.d.ts'
import { APP_URL, BIN_DIR, DATABASE_URL } from './env.ts'

export { expect }

type Schemas = components['schemas']
type Fields<T> = Omit<T, '$schema'>

export const PASSWORD = 'clave-de-prueba-1'
export const OWNER = 'Ana Gómez'
export const OWNER_PIN = '482915'
export const CASHIER = 'Luis Pérez'
export const CASHIER_PIN = '1357'
export const BUSINESS = 'Droguería de prueba SAS'

export type Product = { id: string; presentationId: string; barcode: string }

/** A business of its own, set up through the API as its owner would. */
export class Business {
  readonly email = `e2e-${randomUUID()}@example.com`
  // The API limits logins per address.
  private readonly address = `10.${randomInt(256)}.${randomInt(256)}.${randomInt(256)}`
  readonly request: APIRequestContext

  constructor(request: APIRequestContext) {
    this.request = request
  }

  async open() {
    const { stdout } = await promisify(execFile)(
      path.join(BIN_DIR, 'business'),
      // prettier-ignore
      ['create', '-app-url', APP_URL, '-legal-name', BUSINESS,
        '-document', '900123456', '-dv', '8', '-tax-regime', 'responsable_iva',
        '-owner-name', OWNER, '-owner-email', this.email],
      { env: { ...process.env, DATABASE_URL } },
    )
    const token = /\/crear-clave#(\S+)/.exec(stdout)?.[1]
    if (!token) throw new Error(`no access link in: ${stdout}`)
    await this.send('POST', '/auth/password-setup', {
      email: this.email,
      token,
      password: PASSWORD,
    } satisfies Fields<Schemas['PasswordSetupInputBody']>)
    await this.logIn(this.request)
  }

  /** Logs the owner in, in any browser. */
  async logIn(request: APIRequestContext) {
    const response = await request.post('/api/auth/login', {
      data: { email: this.email, password: PASSWORD },
      headers: { 'X-Forwarded-For': this.address },
    })
    expect(response.status(), await response.text()).toBe(200)
  }

  async addProduct(
    name: string,
    price: Pick<
      Schemas['PresentationCreateFields'],
      'sale_price_cents' | 'tax_type' | 'tax_rate'
    >,
    stock: string,
  ): Promise<Product> {
    const barcode = `77${randomInt(1e10, 1e11)}`
    const product = await this.send<Schemas['ProductDetailBody']>(
      'POST',
      '/products',
      {
        name,
        base_unit: 'unit',
        min_stock: '0',
        is_medicine: false,
        requires_lot: false,
        allow_negative_stock: false,
        presentations: [
          {
            name: 'Unidad',
            conversion_factor: '1',
            price_includes_tax: true,
            barcode,
            ...price,
          },
        ],
      } satisfies Fields<Schemas['CreateProductInputBody']>,
    )
    await this.send('POST', '/inventory/adjustments', {
      id: randomUUID(),
      product_id: product.id,
      type: 'adjustment_in',
      quantity: stock,
      reason_code: 'count_error',
    } satisfies Fields<Schemas['AdjustStockInputBody']>)
    return { id: product.id, presentationId: product.presentations[0].id, barcode }
  }

  /** Opens the only register. Returns the session. */
  async openShift(openingCents: number) {
    const { items } = await this.registers()
    const register = await this.send<Schemas['CashRegisterBody']>(
      'POST',
      `/cash-registers/${items[0].id}/sessions`,
      { opening_cash_cents: openingCents },
    )
    return register.open_session!.id
  }

  async setOwnerPin() {
    await this.send('PUT', '/auth/me/pin', {
      current_password: PASSWORD,
      pin: OWNER_PIN,
    } satisfies Fields<Schemas['SetPINInputBody']>)
  }

  async addCashier(name = CASHIER) {
    const { user } = await this.send<Schemas['UserSavedOutputBody']>(
      'POST',
      '/users',
      {
        full_name: name,
        role: 'cashier',
        pin: CASHIER_PIN,
      } satisfies Fields<Schemas['UserCreateInputBody']>,
    )
    return user.id
  }

  /** Leaves a cashier using the browser, as after changing with their PIN. */
  async switchToCashier() {
    await this.send('POST', '/auth/pin-switch', {
      user_id: await this.addCashier(),
      pin: CASHIER_PIN,
    } satisfies Fields<Schemas['PINSwitchInputBody']>)
  }

  /** Adds a second register to the only location. */
  addRegister(code: string) {
    return this.send<Schemas['CashRegisterBody']>('POST', '/cash-registers', {
      code,
      name: code,
    } satisfies Fields<Schemas['CashRegisterCreateInputBody']>)
  }

  registers = () =>
    this.send<Schemas['CashRegisterListOutputBody']>('GET', '/cash-registers')

  sales = () => this.send<Schemas['SaleListOutputBody']>('GET', '/sales')

  sale = (id: string) =>
    this.send<Schemas['SaleDetailBody']>('GET', `/sales/${id}`)

  shiftReport = (sessionId: string) =>
    this.send<Schemas['CashSessionReportOutputBody']>(
      'GET',
      `/cash-sessions/${sessionId}`,
    )

  async stock(product: Product) {
    const { on_hand } = await this.send<Schemas['ProductBatchesOutputBody']>(
      'GET',
      `/products/${product.id}/batches`,
    )
    return on_hand
  }

  async send<T>(
    method: 'GET' | 'POST' | 'PUT',
    url: string,
    data?: object,
  ): Promise<T> {
    const response = await this.request.fetch(`/api${url}`, { method, data })
    const text = await response.text()
    expect(response.ok(), `${method} ${url}: ${text}`).toBe(true)
    return (text ? JSON.parse(text) : undefined) as T
  }
}

/** `business` is open, with its owner logged in on `page`. */
export const test = base.extend<{ business: Business }>({
  business: async ({ page }, provide) => {
    const business = new Business(page.request)
    await business.open()
    await provide(business)
  },
})
