import { test, expect } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

const user = process.env.KP_E2E_USER || 'admin'
const pass = process.env.KP_E2E_PASS || 'Kernpad@2026'
const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']

async function analyze(page, label, allow = []) {
  const results = await new AxeBuilder({ page }).withTags(WCAG).analyze()
  const serious = results.violations.filter(
    (v) => ['serious', 'critical'].includes(v.impact) && !allow.includes(v.id),
  )
  if (serious.length) {
    console.log(`[a11y:${label}]`, serious.map((v) => `${v.id}(${v.nodes.length})`).join(', '))
  }
  expect(serious, `${label} serious/critical axe violations`).toEqual([])
}

test.describe('WCAG automated axe matrix', () => {
  test('public pages', async ({ page }) => {
    await page.goto('/')
    await analyze(page, 'home')
    const postHref = await page.locator('.postcard-link').first().getAttribute('href').catch(() => null)
    if (postHref) {
      await page.goto(postHref)
      await analyze(page, 'post')
    }
    await page.goto('/archives')
    await analyze(page, 'archives')
    await page.goto('/search?q=Kernpad')
    await analyze(page, 'search')
    await page.goto('/admin/login')
    await analyze(page, 'login')
  })

  test('admin pages', async ({ page }) => {
    await page.goto('/admin/login')
    const u = page.locator('input[autocomplete="username"], input[name="username"], input[type="text"]').first()
    await u.waitFor({ state: 'visible', timeout: 15000 }).catch(() => {})
    if (!(await u.isVisible().catch(() => false))) test.skip(true, 'admin login page unavailable')
    await u.fill(user)
    await page.locator('input[type="password"]').first().fill(pass)
    await page.getByRole('button', { name: /登录|Sign in|Login/i }).first().click()
    await page.waitForURL(/\/admin\/?$/, { timeout: 30000 }).catch(() => {})
    if (!/\/admin/.test(new URL(page.url()).pathname)) test.skip(true, 'admin login failed')
    for (const route of [
      '/admin/',
      '/admin/content',
      '/admin/content/new',
      '/admin/community',
      '/admin/ecosystem',
      '/admin/system',
      '/admin/system?section=ops',
      '/admin/profile',
    ]) {
      await page.goto(route)
      await page.waitForTimeout(800)
      await analyze(page, route)
    }
  })
})
