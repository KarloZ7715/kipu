import { defineConfig, devices } from '@playwright/test'
import { API_PORT, APP_URL } from './e2e/env.ts'

// Drives the built app against the real API and database. Every test opens its
// own business, so tests share nothing and can run at the same time.
export default defineConfig({
  testDir: 'e2e',
  testMatch: '*.e2e.ts',
  outputDir: 'node_modules/.cache/kipu-e2e/results',
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  // A test that needs a second try hides a sale that failed once.
  retries: 0,
  reporter: process.env.CI ? [['list'], ['github']] : 'list',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: APP_URL,
    locale: 'es-CO',
    timezoneId: 'America/Bogota',
    trace: 'retain-on-failure',
  },
  webServer: [
    {
      command: 'node e2e/api-server.ts',
      url: `http://127.0.0.1:${API_PORT}/health`,
      timeout: 180_000,
      stdout: 'pipe',
      stderr: 'pipe',
    },
    {
      command: `pnpm build && pnpm preview --host 127.0.0.1 --port ${new URL(APP_URL).port} --strictPort`,
      url: APP_URL,
      timeout: 180_000,
      env: { VITE_API_TARGET: `http://127.0.0.1:${API_PORT}`, VITE_API_URL: '' },
    },
  ],
})
