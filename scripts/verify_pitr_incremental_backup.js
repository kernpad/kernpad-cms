// verification: PITR snapshots, whole-site incremental backup, drill runs,
// Meilisearch synonyms setting, KMS/Redis status endpoints, secret settings.
const fs = require('fs')
const path = require('path')
const base = process.env.KP_BASE || 'http://127.0.0.1:18106'
const dataDir = process.env.KP_DATA_DIR || path.join(process.cwd(), '.tmp', 'sample')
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
  check('install.version', r.s === 200 && r.j && String(r.j.version || '').startsWith('15.0.'), JSON.stringify(r.j || {}))

  // Settings: new secrets encrypted at rest + synonyms saved.
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: {
    'security.kms_token': 'sample-kms-secret', 'cache.redis_password': 'sample-redis-secret',
    'search.meili_synonyms': 'kernpad, 克恩便笺\n# comment,ignored\nblog, 博客',
    'ops.pitr_enabled': '1', 'ops.pitr_interval_minutes': '5', 'ops.pitr_keep': '3', 'ops.pitr_keep_days': '7',
    'ops.incremental_site_enabled': '1', 'ops.incremental_site_interval_hours': '24', 'ops.incremental_site_keep': '5',
  } } })
  check('settings.kms_redis.save', r.s === 200, r.t.slice(0, 160))
  const dbRaw = fs.readFileSync(path.join(dataDir, 'kernpad.db'))
  check('settings.secret.encrypted_at_rest', !dbRaw.includes('sample-kms-secret') && !dbRaw.includes('sample-redis-secret'))
  r = await req(null, '/api/v1/install/status')
  r = await req(admin, '/api/v1/settings')
  check('settings.synonyms.saved', r.s === 200 && r.j && r.j.settings && r.j.settings['search.meili_synonyms'] === 'kernpad, 克恩便笺\n# comment,ignored\nblog, 博客', (r.j && r.j.settings && r.j.settings['search.meili_synonyms']) || '')

  // KMS/Redis status endpoints (disabled by default).
  r = await req(admin, '/api/v1/ops/kms/status')
  check('kms.status', r.s === 200 && r.j && r.j.enabled === false, r.t.slice(0, 180))
  r = await req(admin, '/api/v1/ops/redis/status')
  check('redis.status', r.s === 200 && r.j && r.j.cache_backend === 'memory', r.t.slice(0, 180))

  // PITR snapshots: run + list + restore via ops restore endpoint is omitted here
  // (covered by restore script); verify files are real site bundles.
  r = await req(admin, '/api/v1/ops/pitr/run', { body: {} })
  const pitrFile = (r.j && r.j.file) || ''
  check('pitr.run', r.s === 200 && /^pitr-.*\.tar\.gz$/.test(pitrFile) && r.j.size > 0, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/pitr')
  check('pitr.list', r.s === 200 && Array.isArray(r.j && r.j.items) && (r.j.items || []).some((x) => x.file === pitrFile), r.t.slice(0, 200))

  // Whole-site incremental: two snapshots should reuse objects on the second run.
  r = await req(admin, '/api/v1/ops/site-incremental/run', { body: {} })
  const snap1 = r.j && r.j.snapshot && r.j.snapshot.id
  check('incremental.run1', r.s === 200 && /^inc-/.test(snap1 || '') && r.j.snapshot.files.length > 0, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/site-incremental/run', { body: {} })
  const snap2 = r.j && r.j.snapshot && r.j.snapshot.id
  check('incremental.run2', r.s === 200 && /^inc-/.test(snap2 || '') && r.j.snapshot.new_objects <= 3, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/site-incremental')
  check('incremental.list', r.s === 200 && Array.isArray(r.j && r.j.items) && r.j.items.some((x) => x.id === snap1) && r.j.items.some((x) => x.id === snap2), r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/site-incremental/restore', { body: { snapshot: 'bad id!' } })
  check('incremental.restore.invalid_id', r.s === 400, r.t.slice(0, 140))

  // Drill run history: ensure a backup exists, run drill now, check records.
  await req(admin, '/api/v1/ops/backup', { body: {} })
  r = await req(admin, '/api/v1/ops/drill/run', { body: {} })
  check('drill.run_now', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 180))
  r = await req(admin, '/api/v1/ops/drill-runs')
  check('drill.runs.list', r.s === 200 && Array.isArray(r.j && r.j.items) && r.j.items.length >= 1 && r.j.last_status === 'ok', r.t.slice(0, 260))

  // Restore safe defaults.
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ops.pitr_enabled': '0', 'ops.incremental_site_enabled': '0' } } })
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
