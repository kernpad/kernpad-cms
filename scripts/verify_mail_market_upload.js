const base = process.env.KP_BASE || 'http://127.0.0.1:18099'
class Jar {
  constructor() { this.c = new Map() }
  take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, path, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + path, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? (typeof opts.body === 'string' || opts.body instanceof FormData ? opts.body : JSON.stringify(opts.body)) : undefined, redirect: opts.redirect || 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : '')); if (!cond) process.exitCode = 1 }
async function adminJar() {
  const jar = new Jar(); await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 160))
  return jar
}
async function main() {
  const admin = await adminJar()
  let r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: {
    'mail.enabled': '1', 'mail.host': '127.0.0.1', 'mail.port': '1', 'mail.tls': 'none', 'mail.username': '', 'mail.password': '', 'mail.from': 'noreply@example.com', 'mail.queue': '1', 'mail.bounce_token': 'samplebounce',
    'readers.captcha': '1', 'readers.verify_email': '0', 'security.captcha_login': '0', 'cache.page_ttl': '60', 'cache.gzip': '1',
    'oauth.wechat_appid': 'wxtest', 'oauth.wechat_secret': 'secret'
  } } })
  check('settings.save', r.s === 200, r.t.slice(0, 120))

  r = await req(null, '/api/v1/auth/captcha')
  check('captcha.image', r.s === 200 && !!r.j.id && !!(r.j.image || r.j.svg), r.t.slice(0, 100))

  const email = 'samplereader' + Date.now() + '@example.com'
  r = await req(null, '/api/v1/reader/register', { body: { email, name: '读者Sample', password: 'Reader@2026' } })
  check('register.captcha_required', r.s === 400 && r.j && r.j.error && r.j.error.code === 'captcha_invalid', r.t.slice(0, 140))

  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'readers.captcha': '0' } } })
  check('settings.captcha_off', r.s === 200)
  r = await req(null, '/api/v1/reader/register', { body: { email, name: '读者Sample', password: 'Reader@2026' } })
  check('register.ok_without_captcha', r.s === 200 || r.s === 201, r.t.slice(0, 140))
  r = await req(null, '/api/v1/reader/register', { body: { email, name: '读者Sample', password: 'Reader@2026' } })
  check('register.duplicate', r.s === 409 || (r.j && r.j.error), r.t.slice(0, 140))
  r = await req(null, '/api/v1/reader/login', { body: { email, password: 'Reader@2026' } })
  check('reader.login', r.s === 200, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'readers.captcha': '1' } } })
  check('settings.captcha_on', r.s === 200)

  r = await req(admin, '/api/v1/mail/templates')
  const d = r.j || {}
  check('mail.templates.read', r.s === 200 && d.defaults && d.defaults['magic.subject'] && d.defaults['verify.subject'] && d.defaults['newsletter.subject'] && d.defaults['form.subject'] && d.defaults['password.subject'], r.t.slice(0, 100))
  r = await req(admin, '/api/v1/mail/templates', { method: 'PUT', body: { templates: { 'magic.subject': '【{{site}}】Sample 登录', 'magic.html': '<p>{{site}} 登录链接：{{link}}</p>' } } })
  check('mail.templates.write', r.s === 200, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/mail/templates')
  check('mail.templates.updated', r.s === 200 && r.j.templates && r.j.templates['magic.subject'] === '【{{site}}】Sample 登录', r.t.slice(0, 160))

  r = await req(null, '/api/v1/auth/forgot', { body: { email: 'admin@example.com' } })
  check('forgot.queued', r.s === 200, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/ops/mail-queue')
  const items = (r.j && r.j.items) || []
  const q = items.find((x) => x.to === 'admin@example.com')
  check('mail.queue.list', r.s === 200 && !!q, 'count=' + items.length + ' ' + r.t.slice(0, 100))
  if (q) {
    r = await req(admin, `/api/v1/ops/mail-queue/${q.id}/retry`, { method: 'POST' })
    check('mail.queue.retry', r.s === 200, r.t.slice(0, 120))
    r = await req(admin, `/api/v1/ops/mail-queue/${q.id}`, { method: 'DELETE' })
    check('mail.queue.delete', r.s === 200, r.t.slice(0, 120))
  }

  r = await req(admin, '/api/v1/ops/cache/stats')
  check('cache.stats', r.s === 200 && r.j && r.j.enabled === true, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/ops/cache/prewarm', { method: 'POST' })
  check('cache.prewarm', r.s === 200 || r.s === 429, r.t.slice(0, 120))

  const fd = new FormData()
  fd.append('file', new Blob(['hello-market-sample']), 'sample-test.kpkg')
  r = await req(admin, '/api/v1/market/center/upload', { method: 'POST', body: fd })
  check('market.upload', r.s === 201 && r.j && r.j.ok && r.j.file === 'sample-test.kpkg' && r.j.sha256, r.t.slice(0, 160))
  if (r.j && r.j.file) {
    const created = await req(admin, '/api/v1/market/center/entries', { method: 'POST', body: { id: 'sample-test', kind: 'plugin', name: 'Sample 测试插件', version: '1.0.0', file: r.j.file, sha256: r.j.sha256, status: 'active' } })
    check('market.entry_create', created.s === 201 || created.s === 409, created.t.slice(0, 120))
    const rr = await req(null, '/api/v1/market/center/files/' + r.j.file)
    check('market.file_public', rr.s === 200 && rr.t === 'hello-market-sample', rr.t.slice(0, 80))
    await req(admin, '/api/v1/market/center/entries/sample-test', { method: 'DELETE' })
  }

  r = await req(null, '/api/v1/mail/bounce/samplebounce?email=samplebounce@example.com', { method: 'POST' })
  check('bounce.ok', r.s === 200 && r.t.includes('已处理退信'), r.t.slice(0, 80))
  r = await req(null, '/api/v1/mail/bounce/wrongtoken', { method: 'POST' })
  check('bounce.invalid', r.s === 404, r.t.slice(0, 80))

  r = await req(null, '/api/v1/login/branding')
  check('branding.public', r.s === 200 && r.j && typeof r.j.site_title === 'string', r.t.slice(0, 120))

  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'mail.enabled': '0', 'mail.queue': '0' } } })
  check('settings.cleanup', r.s === 200)
}
main().catch((e) => { console.error(e); process.exit(1) })
