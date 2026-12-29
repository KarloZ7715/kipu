import { apiClient } from '@/api/client'
import { toHttpError } from '@/providers/data-provider'

/** The percentage a cashier may take off a line alone, such as "7.50". */
export async function getCashierDiscountLimit(): Promise<string> {
  const { data, error, response } = await apiClient.GET('/discount-policy')
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos cargar el tope de descuento.',
    )
  }
  return data.cashier_limit_percent
}

export async function setCashierDiscountLimit(
  percent: string,
): Promise<string> {
  const { data, error, response } = await apiClient.PUT('/discount-policy', {
    body: { cashier_limit_percent: percent },
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos guardar el tope de descuento.',
    )
  }
  return data.cashier_limit_percent
}
