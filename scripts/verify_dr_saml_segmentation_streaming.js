// verification: PITR target restore validation, DR orchestration, SAML 2.0
// status/metadata, Chinese dictionary segmentation, streaming backup settings,
// market payout CSV/reconciliation.
const base = process.env.KP_BASE || 'http://127.0.0.1:18115'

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
  check('install.version', r.s === 200 && r.j && r.j.version === '1.0.0', JSON.stringify(r.j || {}))

  // sample settings exposed and persisted
  r = await req(admin, '/api/v1/settings')
  const st = (r.j && r.j.settings) || {}
  check('settings.dr_saml_keys', r.s === 200 && 'saml.enabled' in st && 'dr.enabled' in st && 'search.cjk_dict' in st && 'ops.backup_media_max_file_mb' in st, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'search.cjk_dict': '克恩便笺,内容系统', 'ops.backup_media_max_file_mb': '32', 'dr.schedule_hours': '6', 'dr.rpo_minutes': '1440' } } })
  check('settings.dr_saml_save', r.s === 200, r.t.slice(0, 200))

  // SAML status + metadata (disabled by default)
  r = await req(null, '/api/v1/sso/saml/status')
  check('saml.status', r.s === 200 && r.j && r.j.enabled === false, r.t.slice(0, 180))
  r = await req(null, '/api/v1/sso/saml/start')
  check('saml.start_requires_enable', r.s >= 400, String(r.s))

  // Chinese dictionary search
  const slug = 'sample-cjk-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample 中文检索', slug, content_raw: '这是一篇关于克恩便笺和内容系统的测试文章', status: 'published' } })
  const cid = r.j && r.j.id
  check('search_cjk.content_create', r.s === 201 && !!cid, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/ops/search/chinese-index', { body: { rebuild: true } })
  check('search_cjk.rebuild', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 180))
  r = await req(null, '/search?q=' + encodeURIComponent('克恩便笺'))
  check('search_cjk.custom_word', r.s === 200 && r.t.includes('Sample 中文检索'), r.s + ' len=' + r.t.length)

  // Market payout CSV export + reconcile
  const entryID = 'sample-mkt-' + Date.now()
  r = await req(admin, '/api/v1/market/center/entries', { body: { id: entryID, kind: 'plugin', name: 'Sample 市场条目', version: '1.0.0', author: 'sample', description: 'payout test', status: 'active' } })
  check('market.entry_create', r.s === 201, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/market/center/admin/payouts', { body: { entry_id: entryID, period: '2026-12', gross_cents: 10000, fee_cents: 1000, currency: 'CNY', note: 'sample payout' } })
  const pid = r.j && r.j.id
  check('payout.create', r.s === 201 && !!pid, r.t.slice(0, 180))
  r = await req(admin, '/api/v1/market/center/admin/payouts/reconcile?period=2026-12')
  check('payout.reconcile', r.s === 200 && r.j && typeof r.j.checked === 'number' && r.j.checked >= 1 && Array.isArray(r.j.anomalies) && typeof r.j.total_net_cents === 'number', r.t.slice(0, 220))
  r = await req(admin, '/api/v1/market/center/admin/payouts/export.csv?period=2026-12')
  check('payout.export_csv', r.s === 200 && /text\/csv/.test(r.h.get('content-type') || '') && r.t.includes('entry_id') && r.t.includes(entryID), r.s + ' ' + (r.h.get('content-type') || ''))

  // PITR manual snapshot + target-time validation
  r = await req(admin, '/api/v1/ops/pitr/run', { method: 'POST', body: {} })
  check('pitr.run', r.s === 200 && r.j && typeof r.j.size === 'number', r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/pitr')
  const pitrCount = (r.j && r.j.items && r.j.items.length) || 0
  check('pitr.list', r.s === 200 && pitrCount >= 1, 'count=' + pitrCount)
  r = await req(admin, '/api/v1/ops/pitr/restore', { body: { time: 'not-a-time' } })
  check('pitr.restore_bad_time', r.s === 400, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/ops/pitr/restore', { body: { time: '2000-01-01 00:00:00' } })
  check('pitr.restore_no_snapshot', r.s === 404, r.t.slice(0, 160))

  // DR orchestration status + manual run
  r = await req(admin, '/api/v1/ops/dr')
  check('dr.status', r.s === 200 && r.j && typeof r.j.rpo_ok === 'boolean' && typeof r.j.enabled === 'boolean', r.t.slice(0, 200))
  r = await req(admin, '/api/v1/ops/dr/run', { body: {} })
  check('dr.run', r.s === 200 && r.j && r.j.ok === true && r.j.run && Array.isArray(r.j.run.steps) && r.j.run.steps.length >= 2, r.t.slice(0, 260))
  r = await req(admin, '/api/v1/ops/dr')
  check('dr.status_after_run', r.s === 200 && r.j && r.j.last_status === 'ok' && Array.isArray(r.j.history) && r.j.history.length >= 1, r.t.slice(0, 200))

  // unauth checks
  r = await req(null, '/api/v1/ops/dr/run', { body: {} })
  check('dr.unauth', r.s === 401 || r.s === 403, String(r.s))
  r = await req(null, '/api/v1/market/center/admin/payouts/reconcile')
  check('payout.reconcile_unauth', r.s === 401 || r.s === 403, String(r.s))

  // cleanup created content/entry/payout
  await req(admin, '/api/v1/content/' + cid, { method: 'DELETE' })
}
main().catch(e => { console.error(e && e.stack || e); process.exit(1) })
