import type { DataProvider } from '@refinedev/core'
import { API_URL } from '@/api/client'

const notImplemented = (method: string): never => {
  throw new Error(`DataProvider.${method} is not wired yet`)
}

export const dataProvider: DataProvider = {
  getApiUrl: () => API_URL,
  getList: () => notImplemented('getList'),
  getOne: () => notImplemented('getOne'),
  create: () => notImplemented('create'),
  update: () => notImplemented('update'),
  deleteOne: () => notImplemented('deleteOne'),
}
