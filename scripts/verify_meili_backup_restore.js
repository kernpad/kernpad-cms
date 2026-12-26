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
  check('install.status.version', r.s === 200 && /^13\./.test((r.j && r.j.version) || ''), (r.j && r.j.version) || r.t.slice(0, 80))

  // Meilisearch settings: fields stored (secret key encrypted at rest), status endpoint answers, disabled index works.
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'search.meili_host': '', 'search.meili_key': 'sample-meili-secret', 'search.meili_index': 'kernpad_v13', 'search.meili_auto': '1' } } })
  check('settings.meili.save', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/settings')
  const st = (r.j && r.j.settings) || {}
  check('settings.meili.roundtrip', r.s === 200 && st['search.meili_key'] === 'sample-meili-secret' && st['search.meili_index'] === 'kernpad_v13' && st['search.meili_auto'] === '1', r.t.slice(0, 200))
  r = await req(admin, '/api/v1/search/meili/status')
  check('meili.status.unconfigured', r.s === 200 && r.j && r.j.configured === false && r.j.index === 'kernpad_v13', r.t.slice(0, 160))
  r = await req(admin, '/api/v1/search/meili/test', { body: {} })
  check('meili.test.unconfigured', r.s === 400, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/search/meili/reindex', { body: {} })
  check('meili.reindex.unconfigured', r.s === 400 || r.s === 502, r.t.slice(0, 140))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'search.meili_key': '', 'search.meili_index': 'kernpad', 'search.meili_auto': '1' } } })

  // Full-site backup: plain tar.gz, listing/preview, encrypted tar.gz.enc, mirror unchanged.
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ops.backup_site': '1', 'ops.backup_passphrase': '', 'ops.backup_mirror': '' } } })
  check('settings.backup.site', r.s === 200)
  r = await req(admin, '/api/v1/ops/backup', { body: {} })
  const file = (r.j && r.j.file) || ''
  check('site.backup.create', r.s === 200 && file.endsWith('.tar.gz'), r.t.slice(0, 180))
  if (file) {
    r = await req(admin, '/api/v1/ops/backups')
    const items = (r.j && r.j.items) || []
    const item = items.find((x) => x.file === file)
    check('site.backup.list', r.s === 200 && !!item && item.site === true && item.encrypted === false, JSON.stringify(item || {}).slice(0, 200))
    r = await req(admin, '/api/v1/ops/backups/preview?file=' + encodeURIComponent(file))
    check('site.backup.preview', r.s === 200 && r.j && r.j.type === 'site-bundle' && r.j.compatible === true && r.j.site && typeof r.j.site.media_files === 'number', r.t.slice(0, 240))
  }
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ops.backup_passphrase': 'sample-backup-pass', 'ops.backup_encrypt': '1' } } })
  check('settings.backup.passphrase', r.s === 200)
  r = await req(admin, '/api/v1/ops/backup', { body: {} })
  const encFile = (r.j && r.j.file) || ''
  check('site.backup.create.encrypted', r.s === 200 && encFile.endsWith('.tar.gz.enc') && r.j && r.j.encrypted === true, r.t.slice(0, 180))
  if (encFile) {
    r = await req(admin, '/api/v1/ops/backups/preview?file=' + encodeURIComponent(encFile))
    check('site.backup.preview.encrypted', r.s === 200 && r.j && r.j.type === 'site-bundle' && r.j.compatible === true, r.t.slice(0, 240))
  }
  // Legacy database-only mode still produces .db backups.
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ops.backup_site': '0', 'ops.backup_passphrase': '' } } })
  r = await req(admin, '/api/v1/ops/backup', { body: {} })
  const dbFile = (r.j && r.j.file) || ''
  check('db.backup.create', r.s === 200 && dbFile.endsWith('.db'), r.t.slice(0, 180))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ops.backup_site': '1' } } })

  // Multi-instance lock table + background jobs still healthy.
  r = await req(admin, '/api/v1/ops/health')
  check('ops.health', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/ops/jobs')
  check('ops.jobs', r.s === 200, r.t.slice(0, 120))

  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
