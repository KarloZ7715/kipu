// Builds the API and the operator command, and runs the API.
import { spawn, spawnSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import path from 'node:path'
import { API_PORT, BACKEND_DIR, BIN_DIR, DATABASE_URL } from './env.ts'

mkdirSync(BIN_DIR, { recursive: true })
const build = spawnSync(
  'go',
  ['build', '-o', BIN_DIR + path.sep, './cmd/api', './cmd/business'],
  { cwd: BACKEND_DIR, stdio: 'inherit' },
)
if (build.status !== 0) process.exit(build.status ?? 1)

const api = spawn(path.join(BIN_DIR, 'api'), {
  stdio: 'inherit',
  env: {
    ...process.env,
    DATABASE_URL,
    HTTP_ADDR: `127.0.0.1:${API_PORT}`,
    COOKIE_SECURE: 'false',
    // Lets each test log in from an address of its own.
    TRUSTED_PROXY_CIDRS: '127.0.0.1/32',
  },
})
api.on('exit', (code) => process.exit(code ?? 1))
for (const signal of ['SIGINT', 'SIGTERM'] as const) {
  process.on(signal, () => api.kill(signal))
}
