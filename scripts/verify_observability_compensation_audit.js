// verification: observability, compensation queue, reliability self-heal,
// audit compliance report, market center publishers/screenshot, search wizard.
const base = process.env.KP_BASE || 'http://127.0.0.1:18112'

class Jar {
  constructor() { this.c = new Map() }
  take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, p, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined, redirect: 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') {
  console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : ''))
  if (!cond) process.exitCode = 1
}
async function adminJar() {
  const jar = new Jar(); await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 200))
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
  check('install.version_18', r.s === 200 && r.j && String(r.j.version || '').startsWith('18.0.'), JSON.stringify(r.j || {}))

  r = await req(null, '/api/v1/ops/observability')
  check('observability.unauth', r.s === 401 || r.s === 403, String(r.s))
  r = await req(admin, '/api/v1/ops/observability')
  check('observability.ok', r.s === 200 && r.j && r.j.services && r.j.services.db && r.j.services.db.ok === true &&
    Array.isArray(r.j.alerts) && r.j.job_counts !== undefined && r.j.compensation_counts !== undefined && r.j.restore, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/observability/alerts/test', { body: {} })
  check('observability.alert_test', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 160))

  r = await req(admin, '/api/v1/ops/reliability')
  check('reliability.ok', r.s === 200 && r.j && r.j.restore && Array.isArray(r.j.before_restore_dirs) &&
    typeof r.j.stale_part_files === 'number' && r.j.compensation_counts && r.j.backup_dir, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/reliability/self-heal', { body: {} })
  check('reliability.self_heal', r.s === 200 && r.j && r.j.ok === true && typeof r.j.removed === 'number', r.t.slice(0, 160))

  r = await req(admin, '/api/v1/ops/compensation')
  check('compensation.list', r.s === 200 && r.j && Array.isArray(r.j.items) && r.j.counts && typeof r.j.counts === 'object', r.t.slice(0, 180))
  r = await req(null, '/api/v1/ops/compensation')
  check('compensation.unauth', r.s === 401 || r.s === 403, String(r.s))

  r = await req(admin, '/api/v1/ops/audit/compliance?days=30')
  check('audit.compliance', r.s === 200 && r.j && r.j.version && r.j.chain && Array.isArray(r.j.entries) &&
    r.j.by_action && typeof r.j.total === 'number', r.t.slice(0, 200))

  // Market publisher + entry meta + screenshot
  const pidName = 'Sample 发布者 ' + Date.now()
  r = await req(admin, '/api/v1/market/center/admin/publishers', { body: { name: pidName, contact: 'pub@example.com', website: 'https://example.com', notes: 'sample test' } })
  const pid = r.j && r.j.id
  check('market.publisher_create', r.s === 201 && !!pid && r.j.status === 'pending', r.t.slice(0, 180))
  r = await req(admin, '/api/v1/market/center/admin/publishers/' + pid + '/verify', { body: {} })
  check('market.publisher_verify', r.s === 200 && r.j && r.j.status === 'verified', r.t.slice(0, 160))
  r = await req(admin, '/api/v1/market/center/admin/publishers')
  check('market.publisher_list', r.s === 200 && r.j && (r.j.items || []).some(p => p.id === pid && p.status === 'verified'), r.t.slice(0, 180))

  const entryID = 'sample-mkt-' + Date.now()
  r = await req(admin, '/api/v1/market/center/entries', { body: { id: entryID, kind: 'plugin', name: 'Sample 市场条目', version: '1.0.0', author: pidName, description: 'sample screenshot test', status: 'active' } })
  check('market.entry_create', r.s === 201, r.t.slice(0, 180))
  r = await req(admin, '/api/v1/market/center/admin/entries/' + entryID + '/meta', { body: { publisher_id: pid, screenshot_url: '', verified_at: new Date().toISOString() } })
  check('market.entry_meta_set', r.s === 200 && r.j && r.j.publisher_id === pid, r.t.slice(0, 180))
  r = await req(admin, '/api/v1/market/center/admin/entries/' + entryID + '/meta')
  check('market.entry_meta_get', r.s === 200 && r.j && r.j.publisher_id === pid, r.t.slice(0, 180))
  r = await req(null, '/api/v1/market/center/entries/' + entryID + '/screenshot.svg')
  check('market.screenshot_svg', r.s === 200 && /image\/svg\+xml/.test(r.h.get('content-type') || '') && r.t.includes('<svg'), r.t.slice(0, 140))
  r = await req(admin, '/api/v1/market/center/entries/' + entryID, { method: 'DELETE' })
  check('market.entry_delete', r.s === 200 || r.s === 204, r.t.slice(0, 120))

  // Search wizard
  r = await req(null, '/api/v1/ops/search-wizard')
  check('search_wizard.unauth', r.s === 401 || r.s === 403, String(r.s))
  r = await req(admin, '/api/v1/ops/search-wizard')
  check('search_wizard.status', r.s === 200 && r.j && Array.isArray(r.j.steps) && typeof r.j.published_count === 'number' &&
    typeof r.j.configured === 'boolean', r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/search-wizard/apply', { body: { apply: false, host: '', index: 'kernpad', timeout: '3', auto: true } })
  check('search_wizard.apply_builtin', r.s === 200 && r.j && r.j.ok === true && Array.isArray(r.j.results), r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/search-wizard/guide')
  check('search_wizard.guide', r.s === 200 && r.j && typeof r.j.markdown === 'string' && r.j.markdown.includes('Meilisearch'), r.t.slice(0, 180))

  // Self-heal removed nothing by default, metrics endpoint should expose gauge names
  r = await req(null, '/metrics')
  check('metrics.gauges', r.s === 200 && r.t.includes('kernpad_alerts_active') && r.t.includes('kernpad_last_backup_age_seconds'), r.t.slice(0, 120))
}
main().catch(e => { console.error(e && e.stack || e); process.exit(1) })
