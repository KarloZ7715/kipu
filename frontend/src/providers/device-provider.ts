import { apiClient } from '@/api/client'
import type { components } from '@/api/schema'
import { toHttpError } from '@/providers/data-provider'

type Schemas = components['schemas']

export type Device = Schemas['DeviceBody']
export type DeviceStatus = Schemas['DeviceStatusOutputBody']
export type AuthorizedDevice = NonNullable<Schemas['AuthorizedDeviceBody']>

/** What the device cookie of this browser is worth. It needs no session. */
export async function getDeviceStatus(): Promise<DeviceStatus> {
  const { data, error, response } = await apiClient.GET('/auth/device')
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos revisar el equipo.')
  }
  return data
}

export async function getDevices(): Promise<Device[]> {
  const { data, error, response } = await apiClient.GET('/devices')
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos cargar los equipos.')
  }
  return data.devices
}

/** Authorizes this browser. */
export async function authorizeDevice(
  name: string,
  cashRegisterId: string | null,
): Promise<Device> {
  const { data, error, response } = await apiClient.POST('/devices', {
    body: { name, cash_register_id: cashRegisterId },
  })
  if (!response.ok || !data) {
    throw toHttpError(response.status, error, 'No pudimos autorizar el equipo.')
  }
  return data
}

export async function revokeDevice(id: string): Promise<void> {
  const { error, response } = await apiClient.POST('/devices/{id}/revoke', {
    params: { path: { id } },
  })
  if (!response.ok) {
    throw toHttpError(response.status, error, 'No pudimos revocar el equipo.')
  }
}
