import { readFileSync } from 'node:fs'
import { randomBytes, generateKeyPairSync, createECDH, createHash } from 'node:crypto'

const base = process.env.KP_BASE || 'http://127.0.0.1:8080'
class Jar {
  constructor() { this.c = new Map() }
  take(r) {
    for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) {
      const [p] = l.split(';')
      const i = p.indexOf('=')
      if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1))
    }
  }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, path, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) {
    const csrf = jar.get('kp_csrf')
    if (csrf) headers['X-CSRF-Token'] = csrf
  }
  const r = await fetch(base + path, {
    method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'),
    headers,
    body: opts.body !== undefined ? (typeof opts.body === 'string' || opts.body instanceof FormData ? opts.body : JSON.stringify(opts.body)) : undefined,
    redirect: opts.redirect || 'manual'
  })
  if (jar) jar.take(r)
  const text = await r.text()
  let json = null
  try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') {
  console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : ''))
  if (!cond) process.exitCode = 1
}
async function adminJar() {
  const jar = new Jar()
  await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 160))
  return jar
}
function b64url(b) { return Buffer.from(b).toString('base64url') }

async function main() {
  const admin = await adminJar()

  // 1) login branding + cache/push settings
  let r = await req(null, '/api/v1/login/branding')
  check('branding.public', r.s === 200 && typeof r.j.site_title === 'string', 'title=' + (r.j && r.j.site_title))
  r = await req(admin, '/api/v1/settings', {
    method: 'PUT',
    body: {
      settings: {
        'appearance.login_title': '欢迎回来 Sample',
        'appearance.login_subtitle': 'Sample 后台',
        'cache.page_ttl': '60',
        'cache.gzip': '1',
        'push.enabled': '1',
        'push.subject': 'mailto:admin@example.com',
        'security.captcha_login': '0'
      }
    }
  })
  check('settings.save', r.s === 200, r.t.slice(0, 120))
  r = await req(null, '/api/v1/login/branding')
  check('branding.updated', r.j && r.j.title === '欢迎回来 Sample' && r.j.subtitle === 'Sample 后台')

  // 2) full-page cache + gzip
  const first = await fetch(base + '/', { headers: { 'Accept-Encoding': 'gzip' } })
  await first.text()
  const second = await fetch(base + '/', { headers: { 'Accept-Encoding': 'gzip' } })
  await second.text()
  const hit = second.headers.get('x-page-cache') || first.headers.get('x-page-cache')
  check('cache.hit', second.headers.get('x-page-cache') === 'HIT', 'h1=' + first.headers.get('x-page-cache') + ' h2=' + second.headers.get('x-page-cache'))
  check('cache.gzip', (second.headers.get('content-encoding') || '') === 'gzip', second.headers.get('content-encoding') || '')

  // 3) captcha: enable, anonymous login should require captcha
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.captcha_login': '1' } } })
  const anon = new Jar()
  await req(anon, '/admin/login')
  r = await req(anon, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  check('captcha.required', r.s === 400 && r.j && r.j.error && r.j.error.code === 'captcha_required', r.t.slice(0, 120))
  r = await req(anon, '/api/v1/auth/captcha')
  check('captcha.issue', r.s === 200 && r.j && r.j.id && /^<svg/.test(r.j.image || ''), 'idlen=' + ((r.j && r.j.id) || '').length)
  r = await req(anon, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026', captcha_id: 'bad', captcha_code: 'XXXX' } })
  check('captcha.invalid', r.s === 400 && r.j && r.j.error && r.j.error.code === 'captcha_invalid', r.t.slice(0, 120))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.captcha_login': '0' } } })

  // 4) mail templates
  r = await req(admin, '/api/v1/mail/templates')
  check('mail.defaults', r.s === 200 && r.j.defaults && r.j.defaults['comment.subject'], Object.keys((r.j && r.j.defaults) || {}).join(','))
  const defaults = r.j.defaults
  const custom = { ...defaults }
  custom['comment.subject'] = 'Sample 新评论：{{title}}'
  custom['comment.html'] = '<p>{{author}} 评论了 {{title}}</p>'
  r = await req(admin, '/api/v1/mail/templates', { method: 'PUT', body: { templates: custom } })
  check('mail.save', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/mail/templates')
  check('mail.saved', r.j.templates && r.j.templates['comment.subject'] === 'Sample 新评论：{{title}}')
  await req(admin, '/api/v1/mail/templates', { method: 'PUT', body: { templates: defaults } })

  // 5) market center
  const pid = 'sample-test-plugin'
  await req(admin, `/api/v1/market/center/entries/${pid}`, { method: 'DELETE' })
  r = await req(admin, '/api/v1/market/center/entries', {
    body: { id: pid, kind: 'plugin', name: 'Sample 测试插件', version: '1.0.0', description: 'sample verify', author: 'verify', file: '', package_url: 'https://example.com/sample.zip', sha256: '', status: 'active' }
  })
  check('market.create', r.s === 200 || r.s === 201, r.t.slice(0, 120))
  r = await req(null, '/api/v1/market/center/index.json')
  check('market.index-public', r.s === 200 && Array.isArray(r.j) && r.j.some((e) => e.id === pid), 'count=' + (Array.isArray(r.j) ? r.j.length : 0))
  r = await req(null, '/api/v1/market/center/themes.json')
  check('market.themes-json', r.s === 200 && Array.isArray(r.j.themes))
  r = await req(null, '/api/v1/market/center/report', { body: { entry_id: pid, reason: 'sample test report', contact: 'verify@example.com' } })
  check('market.report', r.s === 200 || r.s === 201, r.t.slice(0, 100))
  r = await req(admin, '/api/v1/market/center/reports')
  const rep = (r.j.items || r.j.reports || []).find((x) => x.entry_id === pid)
  check('market.reports-list', r.s === 200 && !!rep)
  if (rep) {
    r = await req(admin, `/api/v1/market/center/reports/${rep.id}/resolve`, { body: { takedown: true } })
    check('market.resolve-takedown', r.s === 200, r.t.slice(0, 100))
  }
  r = await req(null, '/api/v1/market/center/entries?kind=plugin')
  check('market.takedown-hidden', r.s === 200 && !((r.j.entries || r.j.items || [])).some((e) => e.id === pid))
  await req(admin, `/api/v1/market/center/entries/${pid}`, { method: 'DELETE' })

  // 6) chunked upload resume + complete
  const png = readFileSync(new URL('../assets/brand/icon-180.png', import.meta.url))
  const uploadId = 'sample' + randomBytes(8).toString('hex')
  const half = Math.floor(png.length / 2)
  const part0 = new FormData()
  part0.append('upload_id', uploadId)
  part0.append('index', '0')
  part0.append('total', '2')
  part0.append('chunk', new Blob([png.subarray(0, half)]), 'part0')
  r = await req(admin, '/api/v1/media/upload-chunk', { body: part0 })
  check('chunk.upload-0', r.s === 200 && r.j.received === 1, r.t.slice(0, 100))
  r = await req(admin, `/api/v1/media/upload/${uploadId}`)
  check('chunk.status', r.s === 200 && Array.isArray(r.j.received) && r.j.received.includes(0) && r.j.total === 2, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/media/upload-complete', { body: { upload_id: uploadId, filename: 'sample-chunk.png', alt: 'sample' } })
  check('chunk.complete-incomplete', r.s === 409, r.t.slice(0, 100))
  const part1 = new FormData()
  part1.append('upload_id', uploadId)
  part1.append('index', '1')
  part1.append('total', '2')
  part1.append('chunk', new Blob([png.subarray(half)]), 'part1')
  r = await req(admin, '/api/v1/media/upload-chunk', { body: part1 })
  check('chunk.upload-1', r.s === 200 && r.j.received === 2, r.t.slice(0, 100))
  r = await req(admin, '/api/v1/media/upload-complete', { body: { upload_id: uploadId, filename: 'sample-chunk.png', alt: 'sample' } })
  check('chunk.complete', r.s === 200 || r.s === 201, r.t.slice(0, 120))
  const mediaId = r.j && (r.j.id || (r.j.media && r.j.media.id))
  if (mediaId) await req(admin, `/api/v1/media/${mediaId}`, { method: 'DELETE' })

  // 7) web push
  r = await req(admin, '/api/v1/push/key')
  check('push.key', r.s === 200 && r.j.enabled === true && r.j.public_key && r.j.public_key.length > 40, r.t.slice(0, 80))
  const ecdh = createECDH('prime256v1')
  ecdh.generateKeys()
  const p256 = ecdh.getPublicKey()
  const auth = randomBytes(16)
  const endpoint = 'https://push.example.com/sample-test-' + randomBytes(4).toString('hex')
  r = await req(admin, '/api/v1/push/subscribe', { body: { endpoint, p256dh: b64url(p256), auth: b64url(auth) } })
  check('push.subscribe', r.s === 200 || r.s === 201, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/push/subscriptions')
  const sub = ((r.j && (r.j.items || r.j.subscriptions)) || []).find((x) => x.endpoint === endpoint)
  check('push.list', r.s === 200 && !!sub)
  r = await req(admin, '/api/v1/push/unsubscribe', { method: 'DELETE', body: { endpoint } })
  check('push.unsubscribe', r.s === 200, r.t.slice(0, 100))

  // 8) OAuth wechat route responds with redirect when configured or 400 unconfigured
  r = await req(null, '/api/v1/oauth/wechat/start', { redirect: 'manual' })
  check('oauth.wechat-route', r.s === 400 || r.s === 302 || r.s === 303, 'status=' + r.s)

  // 9) admin SPA new routes reachable via history fallback
  for (const p of ['/admin/market-center', '/admin/email-templates', '/admin/login']) {
    const res = await fetch(base + p)
    const text = await res.text()
    check('spa.' + p, res.status === 200 && text.includes('<div id="app"'), 'status=' + res.status)
  }
  // restore cache ttl default
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'cache.page_ttl': '60' } } })
}
main().catch((e) => { console.error('FATAL', e); process.exit(1) })
