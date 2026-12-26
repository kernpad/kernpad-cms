// verification against a fresh or pre-installed test server.
const base = process.env.KP_BASE || 'http://127.0.0.1:18100'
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
  check('install.status.version', r.s === 200 && /^12\./.test((r.j && r.j.version) || ''), (r.j && r.j.version) || r.t.slice(0, 80))

  // Settings encryption at rest + API roundtrip.
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'mail.password': 'sample-smtp-secret', 'site.title': 'Kernpad' } } })
  check('settings.secret.save', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/settings')
  check('settings.secret.roundtrip', r.s === 200 && r.j && r.j.settings && r.j.settings['mail.password'] === 'sample-smtp-secret', r.t.slice(0, 160))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'mail.password': '' } } })

  // Revisions: diff, retention limit, restore.
  const slug = 'sample-rev-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample revision', slug, content_raw: 'line one\nline two\nline three', status: 'published' } })
  check('content.create', r.s === 200 || r.s === 201, r.t.slice(0, 140))
  const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
  let cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || 1
  check('content.id', !!cid, JSON.stringify(r.j).slice(0, 140))
  if (cid) {
    r = await req(admin, '/api/v1/content/' + cid, { method: 'PUT', body: { type: 'post', title: 'Sample revision updated', slug, content_raw: 'line one\nline two changed\nline three\nline four', status: 'published', version: cver } })
    check('content.update', r.s === 200, r.t.slice(0, 160))
    cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || (cver + 1)
    r = await req(admin, '/api/v1/content/' + cid + '/revisions')
    const items = (r.j && r.j.items) || []
    check('revisions.list', r.s === 200 && items.length >= 1, 'items=' + items.length)
    if (items.length) {
      const rev = items[items.length - 1]
      r = await req(admin, '/api/v1/content/' + cid + '/revisions/' + rev.id + '/diff')
      const lines = (r.j && r.j.lines) || []
      check('revisions.diff', r.s === 200 && r.j && r.j.added >= 2 && r.j.removed >= 1 && lines.some((l) => l.type === 'add') && lines.some((l) => l.type === 'del'), r.t.slice(0, 200))
      await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'content.revision_limit': '2', 'content.revision_days': '90' } } })
      for (let i = 0; i < 4; i++) {
        r = await req(admin, '/api/v1/content/' + cid, { method: 'PUT', body: { type: 'post', title: 'Sample revision r' + i, slug, content_raw: 'body ' + i, status: 'published', version: cver } })
        cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || (cver + 1)
      }
      r = await req(admin, '/api/v1/content/' + cid + '/revisions')
      const after = (r.j && r.j.items) || []
      check('revisions.retention', r.s === 200 && after.length <= 2 && after.length >= 1, 'items=' + after.length)
      if (after.length) {
        const rid = after[after.length - 1].id
        r = await req(admin, '/api/v1/content/' + cid + '/revisions/' + rid + '/restore', { method: 'POST' })
        check('revisions.restore', r.s === 200, r.t.slice(0, 160))
      }
      await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'content.revision_limit': '50' } } })
    }
  }

  // Theme market backups/rollback route + auto-update settings.
  r = await req(admin, '/api/v1/themes/market')
  check('themes.market', r.s === 200 && Array.isArray(r.j && r.j.items), r.t.slice(0, 120))
  r = await req(admin, '/api/v1/themes/market/nova/backups')
  check('themes.market.backups', r.s === 200 && r.j && Array.isArray(r.j.backups), r.t.slice(0, 120))
  r = await req(admin, '/api/v1/themes/market/nova/rollback', { body: {} })
  check('themes.market.rollback.route', r.s === 200 || r.s === 404, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'theme.auto_update': '0', 'theme.auto_update_keep': '3' } } })
  check('themes.auto_update.settings', r.s === 200)

  // Update mandatory signature trust gate.
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'update.require_signature': '1', 'update.pubkey': '', 'update.manifest_url': 'http://127.0.0.1:1/manifest.json' } } })
  check('update.trust.settings', r.s === 200)
  r = await req(admin, '/api/v1/ops/update/check')
  check('update.trust.reject_insecure', r.s === 422 && r.j && r.j.error && r.j.error.code === 'update_trust_required', r.t.slice(0, 160))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'update.require_signature': '1', 'update.manifest_url': '' } } })

  // Multi-instance lock table + background jobs still healthy.
  r = await req(admin, '/api/v1/ops/health')
  check('ops.health', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/ops/jobs')
  check('ops.jobs', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/ops/backup', { body: {} })
  check('ops.backup.create', r.s === 200, r.t.slice(0, 160))

  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
