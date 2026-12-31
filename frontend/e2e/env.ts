import path from 'node:path'

// Not the ports of `pnpm dev`, so both can run at once.
export const API_PORT = 18080
export const APP_URL = 'http://127.0.0.1:14173'

export const BACKEND_DIR = path.resolve(import.meta.dirname, '../../backend')
export const BIN_DIR = path.resolve(
  import.meta.dirname,
  '../node_modules/.cache/kipu-e2e/bin',
)

/** The API refuses to start with a role that skips row-level security. */
export const DATABASE_URL =
  process.env.KIPU_TEST_DATABASE_URL ||
  'postgres://kipu_app:kipu_app@127.0.0.1:5432/kipu?sslmode=disable'
