import { defineConfig, devices } from '@playwright/test'

const baseURL = (process.env.KP_BASE || 'http://127.0.0.1:8080').replace(/\/$/, '')
const channel = process.env.KP_PW_CHANNEL || undefined

export default defineConfig({
  testDir: './tests',
  globalSetup: './global-setup.js',
  timeout: 45_000,
  expect: { timeout: 8_000 },
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: [['list'], ['html', { outputFolder: 'playwright-report', open: 'never' }]],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'off',
  },
  projects: [
    { name: 'chromium', use: { ...devices['Desktop Chrome'], ...(channel ? { channel } : {}) } },
    { name: 'firefox', use: { ...devices['Desktop Firefox'] } },
    { name: 'webkit', use: { ...devices['Desktop Safari'] } },
  ],
})
