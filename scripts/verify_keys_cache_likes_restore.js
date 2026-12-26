// verification: settings key rotation, shared cache, comment like login guard, restore points.
const fs = require('fs')
const path = require('path')
const base = process.env.KP_BASE || 'http://127.0.0.1:18105'
const dataDir = process.env.KP_DATA_DIR || path.join(process.cwd(), '.tmp', 'sample', 'data')
class Jar {
  constructor() { this.c = new Map() }
  take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, p, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? (typeof opts.body === 'string' || opts.body instanceof FormData ? opts.body : JSON.stringify(opts.body)) : undefined, redirect: opts.redirect || 'manual' })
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
async function ensureInstalled() {
  let r = await req(null, '/api/v1/install/status')
  if (r.j && r.j.installed) return
  r = await req(null, '/api/v1/install', { body: { site_title: 'Kernpad', username: 'admin', email: 'admin@example.com', password: 'Kernpad@2026', sample: true } })
  if (r.s !== 200) throw new Error('install failed ' + r.s + ' ' + r.t.slice(0, 200))
}
async function main() {
  await ensureInstalled()
  const admin = await adminJar()
  let r = await req(null, '/api/v1/install/status')
  check('install.version', r.s === 200 && r.j && String(r.j.version || '').startsWith('14.0.'), JSON.stringify(r.j || {}))

  // Settings encryption at rest + rotation.
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'search.meili_key': 'sample-secret-meili', 'cache.shared': '1', 'comments.like_require_login': '1', 'ops.restore_points_enabled': '1', 'ops.restore_points_interval_minutes': '5', 'ops.restore_points_keep': '3', 'ops.restore_points_keep_days': '7' } } })
  check('settings.shared_cache.save', r.s === 200, r.t.slice(0, 140))
  const dbPath = path.join(dataDir, 'kernpad.db')
  const dbRaw = fs.readFileSync(dbPath)
  check('settings.secret.encrypted_at_rest', !dbRaw.includes('sample-secret-meili'), 'plaintext leaked: ' + dbRaw.includes('sample-secret-meili'))
  const keyPath = path.join(dataDir, 'settings.key')
  const keyBefore = fs.readFileSync(keyPath)
  r = await req(admin, '/api/v1/ops/settings/rotate-key', { body: {} })
  check('settings.rotate_key', r.s === 200 && r.j && r.j.rotated >= 1, r.t.slice(0, 180))
  const keyAfter = fs.readFileSync(keyPath)
  check('settings.rotate_key.keyfile_changed', keyBefore.length === 32 && keyAfter.length === 32 && !keyBefore.equals(keyAfter))
  r = await req(admin, '/api/v1/settings')
  check('settings.rotate_key.readable_after', r.s === 200 && r.j && r.j.settings && r.j.settings['search.meili_key'] === 'sample-secret-meili', r.t.slice(0, 180))

  // Shared page cache + cache stats.
  await req(null, '/')
  await req(null, '/')
  r = await req(admin, '/api/v1/ops/cache/stats')
  check('cache.shared.enabled', r.s === 200 && r.j && r.j.shared === true && r.j.shared_items >= 1, r.t.slice(0, 240))
  r = await req(admin, '/api/v1/ops/cache/clear', { body: {} })
  check('cache.clear', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 140))

  // Comment like requires reader login when enabled.
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'comments.enabled': '1', 'comments.captcha': 'off' } } })
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample comment guard', slug: 'sample-cm-guard', content_raw: 'body', status: 'published' } })
  const post = r.j && (r.j.content || r.j)
  check('comment.post.create', r.s === 200 || r.s === 201, r.t.slice(0, 140))
  const pub = new Jar()
  r = await req(pub, '/')
  const csrf = (pub.get('kp_csrf') || '').trim()
  const form = new URLSearchParams({ csrf, content_id: post.id, author: 'Sample Tester', email: 'sampletester@example.com', body: 'sample like guard test' })
  r = await req(pub, '/comment', { body: form.toString(), headers: { 'Content-Type': 'application/x-www-form-urlencoded' } })
  check('comment.create', r.s === 303 || r.s === 302, 'status=' + r.s)
  r = await req(admin, '/api/v1/comments?status=pending')
  const cds = (r.j && (r.j.items || r.j.comments)) || []
  const cm = Array.isArray(cds) ? cds.find((x) => x.body && x.body.includes('sample like guard test')) : null
  check('comment.pending.found', !!cm, 'count=' + (Array.isArray(cds) ? cds.length : 0))
  if (cm) {
    await req(admin, '/api/v1/comments/' + cm.id + '/status', { body: { status: 'approved' } })
    r = await req(pub, '/comment/' + cm.id + '/like', { method: 'POST' })
    check('comment.like.requires_login', r.s === 401 && r.j && r.j.error && r.j.error.code === 'login_required', r.t.slice(0, 140))
    await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'comments.like_require_login': '0' } } })
    r = await req(pub, '/comment/' + cm.id + '/like', { method: 'POST' })
    check('comment.like.anonymous_after_disable', r.s === 200 && r.j && r.j.liked === true, r.t.slice(0, 140))
  }

  // Restore points: create/list/status/delete.
  r = await req(admin, '/api/v1/ops/restore-points', { body: {} })
  const rpFile = (r.j && r.j.file) || ''
  check('restore_point.create', r.s === 200 && /\.tar\.gz$/.test(rpFile), r.t.slice(0, 180))
  r = await req(admin, '/api/v1/ops/restore-points')
  const rpItems = (r.j && r.j.items) || []
  check('restore_point.list', r.s === 200 && rpItems.some((x) => x.file === rpFile), r.t.slice(0, 180))
  r = await req(admin, '/api/v1/ops/restore/status')
  check('restore.status', r.s === 200 && r.j && 'last' in r.j && 'pending' in r.j, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/ops/restore-points/cleanup', { body: {} })
  check('restore_point.cleanup', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 140))
  if (rpFile) {
    r = await req(admin, '/api/v1/ops/restore-points/' + encodeURIComponent(rpFile), { method: 'DELETE' })
    check('restore_point.delete', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 140))
  }

  // Restore settings back to safe defaults for other tests.
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'cache.shared': '0', 'comments.like_require_login': '0', 'ops.restore_points_enabled': '0', 'search.meili_key': '' } } })
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
