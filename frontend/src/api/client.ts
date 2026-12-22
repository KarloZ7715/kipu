import createClient from 'openapi-fetch'
import type { paths } from './schema'

// Default to the same-origin /api prefix (proxied by Vite in dev) so HTTP-only
// SameSite=Lax cookies and Go's CrossOriginProtection work without CORS.
export const API_URL = import.meta.env.VITE_API_URL || '/api'

export const apiClient = createClient<paths>({
  baseUrl: API_URL,
  credentials: 'include',
})
