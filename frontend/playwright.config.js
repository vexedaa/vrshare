import { defineConfig } from '@playwright/test'

const baseURL = 'http://127.0.0.1:4192'
export default defineConfig({
  testDir: './tests',
  use: { baseURL, viewport: { width: 900, height: 560 } },
  webServer: {
    command: 'npm run preview -- --host 127.0.0.1 --port 4192 --strictPort',
    url: baseURL,
    reuseExistingServer: false,
  },
})
