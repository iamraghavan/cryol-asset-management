import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: './e2e',
  testMatch: ['dashboard.spec.ts', 'operations.spec.ts', 'organizations.spec.ts', 'maintenance.spec.ts'],
  use: { baseURL: 'http://127.0.0.1:18082' },
  webServer: {
    command: 'corepack pnpm exec vite --host 127.0.0.1 --port 18082 --strictPort',
    url: 'http://127.0.0.1:18082', reuseExistingServer: !process.env.CI,
  },
})
