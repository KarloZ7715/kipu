import type { CrudSort, DataProvider, HttpError } from '@refinedev/core'
import { API_URL, apiClient } from '@/api/client'
import type { components, operations } from '@/api/schema'

export type Category = components['schemas']['CategoryBody']
export type Product = components['schemas']['ProductBody']
export type ProductDetail = components['schemas']['ProductDetailBody']
export type Presentation = components['schemas']['PresentationBody']
export type LookupResult = components['schemas']['LookupResultBody']
export type ProductSort = NonNullable<
  NonNullable<operations['list-products']['parameters']['query']>['sort']
>
export type CreateProductPayload = components['schemas']['CreateProductInputBody']
export type UpdateProductPayload = components['schemas']['UpdateProductInputBody']
export type CreatePresentationPayload =
  components['schemas']['PresentationCreateFields']
export type UpdatePresentationPayload =
  components['schemas']['UpdatePresentationInputBody']
export type ImportValidationReport =
  components['schemas']['ImportValidationBody']
export type ImportCommitResult = components['schemas']['ImportCommitBody']
export type ImportRowError = components['schemas']['ImportRowErrorBody']
export type ImportRowWarning = components['schemas']['ImportRowWarningBody']

type ProblemError = components['schemas']['ErrorModel'] | undefined

export interface CatalogHttpError extends HttpError {
  detail?: string
  problemErrors?: components['schemas']['ErrorDetail'][] | null
}

export function toHttpError(
  statusCode: number,
  problem: ProblemError,
  fallbackMessage: string,
): CatalogHttpError {
  return {
    message: problem?.detail || problem?.title || fallbackMessage,
    statusCode,
    detail: problem?.detail,
    problemErrors: problem?.errors,
  }
}

export function isConflictError(err: unknown): err is CatalogHttpError {
  return (
    typeof err === 'object' &&
    err !== null &&
    'statusCode' in err &&
    (err as { statusCode?: number }).statusCode === 409
  )
}

export function getCatalogErrorStatus(err: unknown): number | undefined {
  if (typeof err !== 'object' || err === null) return undefined
  const obj = err as { statusCode?: number; status?: number }
  return obj.statusCode ?? obj.status
}

export function mapCatalogErrorMessage(err: unknown, fallback: string): string {
  const status = getCatalogErrorStatus(err)
  if (status === 401) {
    return 'Tu sesión expiró. Inicia sesión de nuevo.'
  }
  if (status === 403) {
    return 'No tienes permiso para modificar el catálogo.'
  }
  if (status === 404) {
    return 'Este registro ya no existe. Recarga la lista.'
  }
  if (status === 409) {
    return 'Ya existe un registro igual o está en uso.'
  }
  if (status === 422) {
    return 'Revisa los datos ingresados: hay un valor inválido.'
  }
  return fallback
}

export async function getPresentation(id: string): Promise<Presentation> {
  const { data, error, response } = await apiClient.GET('/presentations/{id}', {
    params: { path: { id } },
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos consultar la presentación.',
    )
  }
  return data
}

export async function lookupBarcode(
  code: string,
): Promise<LookupResult | null> {
  const trimmed = code.trim()
  if (!trimmed) return null
  const { data, error, response } = await apiClient.GET('/catalog/barcode', {
    params: { query: { code: trimmed } },
  })
  if (response.status === 404) return null
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos consultar el código de barras.',
    )
  }
  return data
}

export async function createPresentation(
  productId: string,
  body: CreatePresentationPayload,
): Promise<Presentation> {
  const { data, error, response } = await apiClient.POST(
    '/products/{product_id}/presentations',
    {
      params: { path: { product_id: productId } },
      body,
    },
  )
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos crear la presentación.',
    )
  }
  return data
}

export async function updatePresentation(
  id: string,
  body: UpdatePresentationPayload,
): Promise<Presentation> {
  const { data, error, response } = await apiClient.PUT('/presentations/{id}', {
    params: { path: { id } },
    body,
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos actualizar la presentación.',
    )
  }
  return data
}

export async function deletePresentation(id: string): Promise<void> {
  const { error, response } = await apiClient.DELETE('/presentations/{id}', {
    params: { path: { id } },
  })
  if (!response.ok) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos eliminar la presentación.',
    )
  }
}

export function getImportTemplateUrl(format: 'xlsx' | 'csv'): string {
  return `${API_URL}/catalog/import/template?format=${format}`
}

function buildImportFormData(file: File): FormData {
  const fd = new FormData()
  fd.append('file', file, file.name)
  return fd
}

export async function validateCatalogImport(
  file: File,
): Promise<ImportValidationReport> {
  const { data, error, response } = await apiClient.POST(
    '/catalog/import/validate',
    {
      body: { file: '' },
      bodySerializer: () => buildImportFormData(file),
    },
  )
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos validar el archivo de importación.',
    )
  }
  return data
}

export async function commitCatalogImport(
  file: File,
): Promise<ImportCommitResult> {
  const { data, error, response } = await apiClient.POST('/catalog/import', {
    body: { file: '' },
    bodySerializer: () => buildImportFormData(file),
  })
  if (!response.ok || !data) {
    throw toHttpError(
      response.status,
      error,
      'No pudimos completar la importación.',
    )
  }
  return data
}

function mapProductSorter(sorters?: CrudSort[]): ProductSort | undefined {
  const first = sorters?.[0]
  if (!first) return undefined
  if (first.field === 'name') {
    return first.order === 'desc' ? 'name_desc' : 'name_asc'
  }
  if (first.field === 'created_at') {
    return first.order === 'asc' ? 'created_asc' : 'created_desc'
  }
  if (first.field === 'updated_at' && first.order === 'desc') {
    return 'updated_desc'
  }
  return undefined
}

export const dataProvider: DataProvider = {
  getApiUrl: () => API_URL,

  getList: async ({ resource, pagination, filters, sorters }) => {
    if (resource === 'categories') {
      const { data, error, response } = await apiClient.GET('/categories')
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos cargar las categorías.',
        )
      }
      return {
        data: data.items as never,
        total: data.total,
      }
    }

    if (resource === 'products') {
      const current = pagination?.currentPage ?? 1
      const pageSize = pagination?.pageSize ?? 25
      const query: NonNullable<
        operations['list-products']['parameters']['query']
      > = {
        limit: pageSize,
        offset: Math.max(0, (current - 1) * pageSize),
      }

      const sort = mapProductSorter(sorters)
      if (sort) {
        query.sort = sort
      }

      if (filters) {
        for (const filter of filters) {
          if (!('field' in filter) || filter.value === undefined || filter.value === '' || filter.value === null) {
            continue
          }
          if (filter.field === 'q') {
            query.q = String(filter.value)
          } else if (filter.field === 'category_id') {
            query.category_id = String(filter.value)
          } else if (filter.field === 'is_active') {
            const val = String(filter.value)
            if (val === 'true' || val === 'false') {
              query.is_active = val
            }
          }
        }
      }

      const { data, error, response } = await apiClient.GET('/products', {
        params: { query },
      })
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos cargar los productos.',
        )
      }
      return {
        data: data.items as never,
        total: data.total,
      }
    }

    throw new Error(`Unsupported resource for getList: ${resource}`)
  },

  getOne: async ({ resource, id }) => {
    const resourceId = String(id)
    if (resource === 'products') {
      const { data, error, response } = await apiClient.GET('/products/{id}', {
        params: { path: { id: resourceId } },
      })
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos cargar el producto.',
        )
      }
      return { data: data as never }
    }

    if (resource === 'categories') {
      const { data, error, response } = await apiClient.GET('/categories/{id}', {
        params: { path: { id: resourceId } },
      })
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos cargar la categoría.',
        )
      }
      return { data: data as never }
    }

    throw new Error(`Unsupported resource for getOne: ${resource}`)
  },

  create: async ({ resource, variables }) => {
    if (resource === 'categories') {
      const { data, error, response } = await apiClient.POST('/categories', {
        body: variables as components['schemas']['CategoryWriteInputBody'],
      })
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos crear la categoría.',
        )
      }
      return { data: data as never }
    }

    if (resource === 'products') {
      const { data, error, response } = await apiClient.POST('/products', {
        body: variables as CreateProductPayload,
      })
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos crear el producto.',
        )
      }
      return { data: data as never }
    }

    throw new Error(`Unsupported resource for create: ${resource}`)
  },

  update: async ({ resource, id, variables }) => {
    const resourceId = String(id)
    if (resource === 'categories') {
      const { data, error, response } = await apiClient.PUT(
        '/categories/{id}',
        {
          params: { path: { id: resourceId } },
          body: variables as components['schemas']['CategoryUpdateInputBody'],
        },
      )
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos actualizar la categoría.',
        )
      }
      return { data: data as never }
    }

    if (resource === 'products') {
      const { data, error, response } = await apiClient.PUT('/products/{id}', {
        params: { path: { id: resourceId } },
        body: variables as UpdateProductPayload,
      })
      if (!response.ok || !data) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos actualizar el producto.',
        )
      }
      return { data: data as never }
    }

    if (resource === 'presentations') {
      const updated = await updatePresentation(
        resourceId,
        variables as UpdatePresentationPayload,
      )
      return { data: updated as never }
    }

    throw new Error(`Unsupported resource for update: ${resource}`)
  },

  deleteOne: async ({ resource, id }) => {
    const resourceId = String(id)
    if (resource === 'categories') {
      const { error, response } = await apiClient.DELETE('/categories/{id}', {
        params: { path: { id: resourceId } },
      })
      if (!response.ok) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos eliminar la categoría.',
        )
      }
      return { data: { id: resourceId } as never }
    }

    if (resource === 'products') {
      const { error, response } = await apiClient.DELETE('/products/{id}', {
        params: { path: { id: resourceId } },
      })
      if (!response.ok) {
        throw toHttpError(
          response.status,
          error,
          'No pudimos eliminar el producto.',
        )
      }
      return { data: { id: resourceId } as never }
    }

    if (resource === 'presentations') {
      await deletePresentation(resourceId)
      return { data: { id: resourceId } as never }
    }

    throw new Error(`Unsupported resource for deleteOne: ${resource}`)
  },
}
