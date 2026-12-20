import { execFileSync } from 'node:child_process'
import path from 'node:path'

const rootDir = path.resolve(import.meta.dirname, '..')
const cliPath = path.join(rootDir, 'node_modules', 'openapi-typescript', 'bin', 'cli.js')
const specUrl =
  process.env.VITE_OPENAPI_URL || 'http://localhost:8080/openapi.json'
const outputPath = path.join(rootDir, 'src', 'api', 'schema.d.ts')

execFileSync(process.execPath, [cliPath, specUrl, '-o', outputPath], {
  stdio: 'inherit',
})
