// verification: leader election status, lightweight WAF, revision 3-way
// merge, theme i18n hardcoded-text check, marketplace screenshot upload +
// payout ledger, Chinese search token index status/rebuild.
const base = process.env.KP_BASE || 'http://127.0.0.1:18113'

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
async function reqForm(jar, p, fd) {
  const headers = {}
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + p, { method: 'POST', headers, body: fd, redirect: 'manual' })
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

  // Leader election status (default database-lock mode)
  r = await req(null, '/api/v1/ops/leader')
  check('leader.unauth', r.s === 401 || r.s === 403, String(r.s))
  r = await req(admin, '/api/v1/ops/leader')
  check('leader.status', r.s === 200 && r.j && typeof r.j.instance === 'string' && r.j.instance.length > 0 &&
    typeof r.j.status === 'string' && r.j.active === true, r.t.slice(0, 200))

  // Revision 3-way merge
  const slug = 'sample-merge-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample Merge Test', slug, content_raw: 'a\nb\n', status: 'draft' } })
  const cid = r.j && r.j.id
  let ver = r.s === 201 ? r.j.version : 0
  check('merge.content_create', r.s === 201 && !!cid, r.t.slice(0, 160))
  for (const content of ['A\nb\n', 'a\nB\n', 'A\nb\n']) {
    const cur = (await req(admin, '/api/v1/content/' + cid)).j
    r = await req(admin, '/api/v1/content/' + cid, { method: 'PUT', body: { title: 'Sample Merge Test', content_raw: content, version: cur.version } })
    ver = r.j && r.j.version || ver
  }
  r = await req(admin, '/api/v1/content/' + cid + '/revisions')
  const revs = r.j && r.j.items || []
  let baseId = '', theirsId = ''
  for (const item of revs) {
    const d = (await req(admin, '/api/v1/content/' + cid + '/revisions/' + item.id)).j
    if (d && d.content_raw === 'a\nb\n') baseId = item.id
    if (d && d.content_raw === 'a\nB\n') theirsId = item.id
  }
  check('merge.revisions_found', !!baseId && !!theirsId && revs.length >= 2, JSON.stringify(revs.length))
  r = await req(admin, '/api/v1/content/' + cid + '/revisions/merge', { body: { base: baseId, ours: 'current', theirs: theirsId } })
  check('merge.three_way', r.s === 200 && r.j && r.j.auto === true && Array.isArray(r.j.conflicts) && r.j.conflicts.length === 0 &&
    String(r.j.merged || '').replace(/\r/g, '') === 'A\nB\n', r.t.slice(0, 220))
  await req(admin, '/api/v1/content/' + cid, { method: 'DELETE' })

  // Theme i18n hardcoded audit
  r = await req(null, '/api/v1/themes/nova/i18n-check')
  check('theme.i18n_unauth', r.s === 401 || r.s === 403, String(r.s))
  r = await req(admin, '/api/v1/themes/nova/i18n-check')
  check('theme.i18n_check', r.s === 200 && r.j && r.j.theme === 'nova' && typeof r.j.total_cjk === 'number' &&
    typeof r.j.checked_files === 'number' && Array.isArray(r.j.files), r.t.slice(0, 220))

  // Chinese search index status + rebuild + search config
  r = await req(admin, '/api/v1/ops/search/chinese-index')
  check('search_cjk.status', r.s === 200 && r.j && typeof r.j.token_rows === 'number' && typeof r.j.index_count === 'number' &&
    typeof r.j.driver === 'string' && Array.isArray(undefined) === false, r.t.slice(0, 220))
  r = await req(admin, '/api/v1/ops/search/chinese-index', { body: { rebuild: true } })
  check('search_cjk.rebuild', r.s === 200 && r.j && r.j.ok === true && typeof r.j.indexed === 'number', r.t.slice(0, 180))
  r = await req(admin, '/api/v1/search/config')
  check('search_cjk.config', r.s === 200 && r.j && typeof r.j.mysql_ngram === 'boolean' && typeof r.j.pg_trgm === 'boolean', r.t.slice(0, 160))

  // Marketplace screenshot upload + public image serving
  const entryID = 'sample-mkt-' + Date.now()
  r = await req(admin, '/api/v1/market/center/entries', { body: { id: entryID, kind: 'plugin', name: 'Sample 市场条目', version: '1.0.0', author: 'sample', description: 'screenshot upload test', status: 'active' } })
  check('market.entry_create', r.s === 201, r.t.slice(0, 180))
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64')
  let fd = new FormData(); fd.append('file', new Blob([png], { type: 'image/png' }), 'shot.png')
  r = await reqForm(admin, '/api/v1/market/center/admin/entries/' + entryID + '/screenshot', fd)
  const shotURL = r.j && r.j.screenshot_url
  check('market.screenshot_upload', r.s === 200 && r.j && r.j.ok === true && !!shotURL, r.t.slice(0, 180))
  if (shotURL) {
    r = await req(null, shotURL)
    check('market.screenshot_public', r.s === 200 && /image\/png/.test(r.h.get('content-type') || '') && r.t.length > 0, r.s + ' ' + (r.h.get('content-type') || ''))
  }
  fd = new FormData(); fd.append('file', new Blob([Buffer.from('not an image')], { type: 'text/plain' }), 'bad.png')
  r = await reqForm(admin, '/api/v1/market/center/admin/entries/' + entryID + '/screenshot', fd)
  check('market.screenshot_reject_bad', r.s === 400, r.t.slice(0, 140))

  // Marketplace payout ledger CRUD
  r = await req(admin, '/api/v1/market/center/admin/payouts', { body: { entry_id: entryID, period: '2026-12', gross_cents: 10000, fee_cents: 1000, currency: 'CNY', note: 'sample payout' } })
  const pid = r.j && r.j.id
  check('payout.create', r.s === 201 && !!pid && r.j.net_cents === 9000 && r.j.status === 'pending', r.t.slice(0, 180))
  r = await req(admin, '/api/v1/market/center/admin/payouts')
  check('payout.list', r.s === 200 && r.j && (r.j.items || []).some(p => p.id === pid) && r.j.net_cents >= 9000, r.t.slice(0, 180))
  r = await req(admin, '/api/v1/market/center/admin/payouts/' + pid + '/settle', { method: 'POST', body: {} })
  check('payout.settle', r.s === 200 && r.j && r.j.status === 'settled', r.t.slice(0, 160))
  r = await req(admin, '/api/v1/market/center/admin/payouts/' + pid, { method: 'DELETE' })
  check('payout.delete_settled_blocked', r.s === 409, String(r.s))
  r = await req(admin, '/api/v1/market/center/admin/payouts', { body: { entry_id: entryID, period: '2026-12', gross_cents: 500, fee_cents: 50 } })
  const pid2 = r.j && r.j.id
  r = await req(admin, '/api/v1/market/center/admin/payouts/' + pid2, { method: 'DELETE' })
  check('payout.delete_pending', r.s === 200, String(r.s))
  await req(admin, '/api/v1/market/center/entries/' + entryID, { method: 'DELETE' })

  // WAF (run last: bans the client IP while enabled)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.waf_enabled': '1', 'security.rate_limit_rpm': '60', 'security.waf_ban_minutes': '1' } } })
  check('waf.enable', r.s === 200, r.t.slice(0, 140))
  r = await req(null, '/?q=../etc/passwd')
  check('waf.block_traversal', r.s === 403 && r.j && r.j.error && r.j.error.code === 'waf_blocked', r.t.slice(0, 140))
  r = await req(null, '/?q=normal')
  check('waf.ban_after_hit', r.s === 403 && r.j && r.j.error && r.j.error.code === 'waf_banned', r.t.slice(0, 140))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.waf_enabled': '0' } } })
  check('waf.disable', r.s === 200, r.t.slice(0, 140))
  r = await req(null, '/?q=normal')
  check('waf.allow_after_disable', r.s === 200, String(r.s))
}
main().catch(e => { console.error(e && e.stack || e); process.exit(1) })
