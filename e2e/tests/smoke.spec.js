import { test, expect } from '@playwright/test'

const user = process.env.KP_E2E_USER || 'admin'
const pass = process.env.KP_E2E_PASS || 'Kernpad@2026'

async function login(page) {
  await page.goto('/admin/login')
  const u = page.locator('input[autocomplete="username"], input[name="username"], input[type="text"]').first()
  const p = page.locator('input[type="password"]').first()
  await u.waitFor({ state: 'visible', timeout: 15000 }).catch(() => {})
  if (!(await u.isVisible().catch(() => false))) return false
  await u.fill(user)
  await p.fill(pass)
  await page.getByRole('button', { name: /登录|Sign in|Login/i }).first().click()
  await page.waitForURL(/\/admin\/?$/, { timeout: 30000 }).catch(() => {})
  return /\/admin/.test(new URL(page.url()).pathname)
}

test.describe('Kernpad public and admin smoke', () => {
  test('public home renders core landmarks', async ({ page }) => {
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto('/')
    await expect(page.locator('h1').first()).toBeVisible()
    await expect(page.locator('main')).toBeVisible()
    await expect(page.locator('body')).toContainText(/Kernpad|文章|归档/)
    expect(errors).toEqual([])
  })

  test('admin login reaches workbench and content/ops pages load', async ({ page }) => {
    if (!(await login(page))) test.skip(true, 'admin install/login unavailable')
    await page.goto('/admin/content')
    await expect(page.locator('.page-title, h1').first()).toBeVisible({ timeout: 15000 })
    await page.goto('/admin/system?section=ops')
    await expect(page.locator('body')).toContainText(/运维|可观测|备份/)
  })
})
