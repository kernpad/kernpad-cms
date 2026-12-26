// Installs the CI/test site once via the public install form. Existing sites
// (KP_E2E_NO_INSTALL=1 or an already-installed instance) are left untouched.
export default async function globalSetup() {
  if (process.env.KP_E2E_NO_INSTALL === '1') return
  const base = (process.env.KP_BASE || 'http://127.0.0.1:8080').replace(/\/$/, '')
  const user = process.env.KP_E2E_USER || 'admin'
  const pass = process.env.KP_E2E_PASS || 'Kernpad@2026'
  const email = process.env.KP_E2E_EMAIL || 'admin@example.com'
  const page = await fetch(`${base}/install`, { redirect: 'manual' })
  const rawCookies = page.headers.getSetCookie ? page.headers.getSetCookie() : []
  const csrfPair = rawCookies.find((c) => c.startsWith('kp_csrf='))
  const csrf = csrfPair ? csrfPair.split(';')[0].split('=').slice(1).join('=') : ''
  const form = new URLSearchParams({
    csrf, site_title: 'Kernpad E2E', username: user, email, password: pass, sample: '1',
  })
  const res = await fetch(`${base}/install`, {
    method: 'POST',
    redirect: 'manual',
    headers: {
      'Content-Type': 'application/x-www-form-urlencoded',
      ...(csrf ? { Cookie: `kp_csrf=${csrf}`, 'X-CSRF-Token': csrf } : {}),
    },
    body: form,
  })
  if (![200, 201, 302, 303, 400].includes(res.status)) {
    throw new Error(`E2E install failed: HTTP ${res.status}`)
  }
}
