// verification: external cron scheduler, SCIM provisioning, LDAP settings,
// forced 2FA policy, Redis mode settings, market review workflow.
const fs = require('fs')
const path = require('path')
const base = process.env.KP_BASE || 'http://127.0.0.1:18107'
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
  if (opts.body !== undefined && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined, redirect: 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text }
}
function check(name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : '')); if (!cond) process.exitCode = 1 }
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
  check('install.version', r.s === 200 && r.j && String(r.j.version || '').startsWith('16.0.'), JSON.stringify(r.j || {}))

  // Cron scheduler token gate
  r = await req(null, '/api/v1/cron/cache-cleanup', { method: 'POST', body: {} })
  check('cron.disabled_without_token', r.s === 403 && r.j && r.j.error && r.j.error.code === 'cron_disabled', r.t.slice(0, 160))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ops.scheduler_token': 'cron-secret-sample', 'cache.redis_mode': 'sentinel', 'cache.redis_master_name': 'mymaster', 'cache.redis_sentinels': '10.0.0.1:26379, 10.0.0.2:26379', 'search.meili_synonyms': 'kernpad,克恩便笺' } } })
  check('settings.save', r.s === 200, r.t.slice(0, 160))
  r = await req(null, '/api/v1/cron/cache-cleanup', { method: 'POST', body: {}, headers: { 'X-Kernpad-Cron-Token': 'wrong' } })
  check('cron.wrong_token', r.s === 401, r.t.slice(0, 160))
  r = await req(null, '/api/v1/cron/cache-cleanup', { method: 'POST', body: {}, headers: { 'X-Kernpad-Cron-Token': 'cron-secret-sample' } })
  check('cron.run_ok', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 200))
  const dbRaw = fs.readFileSync(path.join(dataDir, 'kernpad.db'))
  check('cron.secret_encrypted_at_rest', !dbRaw.includes('cron-secret-sample'))

  // Redis status reflects sentinel mode
  r = await req(admin, '/api/v1/ops/redis/status')
  check('redis.mode_sentinels', r.s === 200 && r.j && r.j.mode === 'sentinel' && r.j.master_name === 'mymaster' && r.j.sentinels === 2, r.t.slice(0, 240))

  // SCIM disabled then enabled
  r = await req(null, '/api/v1/scim/v2/ServiceProviderConfig', { headers: { Authorization: 'Bearer x' } })
  check('scim.disabled', r.s === 403 && r.j && r.j.error && r.j.error.code === 'scim_disabled', r.t.slice(0, 160))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'sso.scim_enabled': '1', 'sso.scim_token': 'scim-secret-sample', 'sso.default_role': 'author' } } })
  check('scim.settings_save', r.s === 200)
  r = await req(null, '/api/v1/scim/v2/ServiceProviderConfig', { headers: { Authorization: 'Bearer scim-secret-sample' } })
  check('scim.config', r.s === 200 && r.j && r.j.patch && r.j.patch.supported === true, r.t.slice(0, 180))
  r = await req(null, '/api/v1/scim/v2/Users', { method: 'POST', body: { userName: 'scim-user', displayName: 'SCIM User', emails: [{ value: 'scim-user@example.com', primary: true }], active: true }, headers: { Authorization: 'Bearer scim-secret-sample' } })
  const scimId = (r.j && r.j.id) || ''
  check('scim.create_user', r.s === 201 && scimId && r.j.userName === 'scim-user', r.t.slice(0, 220))
  r = await req(null, '/api/v1/scim/v2/Users?filter=' + encodeURIComponent('userName eq "scim-user"'), { headers: { Authorization: 'Bearer scim-secret-sample' } })
  check('scim.list_filter', r.s === 200 && r.j && r.j.totalResults >= 1 && (r.j.Resources || []).some((u) => u.id === scimId), r.t.slice(0, 220))
  r = await req(null, '/api/v1/scim/v2/Users/' + scimId, { method: 'PATCH', body: { schemas: ['urn:ietf:params:scim:api:messages:2.0:PatchOp'], Operations: [{ op: 'replace', path: 'active', value: false }] }, headers: { Authorization: 'Bearer scim-secret-sample' } })
  check('scim.patch_disable', r.s === 200 && r.j && r.j.active === false, r.t.slice(0, 220))
  r = await req(null, '/api/v1/scim/v2/Users/' + scimId, { headers: { Authorization: 'Bearer scim-secret-sample' } })
  check('scim.get_user', r.s === 200 && r.j && r.j.active === false, r.t.slice(0, 200))

  // LDAP settings saved (server address unreachable is fine, only config persistence)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.ldap_enabled': '1', 'security.ldap_url': 'ldap://127.0.0.1:389', 'security.ldap_base_dn': 'dc=example,dc=com', 'security.ldap_bind_password': 'ldap-secret-sample' } } })
  check('ldap.settings_save', r.s === 200)
  r = await req(admin, '/api/v1/settings')
  check('ldap.settings_persisted', r.s === 200 && r.j && r.j.settings && r.j.settings['security.ldap_url'] === 'ldap://127.0.0.1:389', (r.j && r.j.settings && r.j.settings['security.ldap_url']) || '')
  const dbRaw2 = fs.readFileSync(path.join(dataDir, 'kernpad.db'))
  check('ldap.secret_encrypted_at_rest', !dbRaw2.includes('ldap-secret-sample'))

  // Forced 2FA policy blocks local login without TOTP
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.require_2fa': 'admins' } } })
  check('require_2fa.save', r.s === 200)
  const jar2 = new Jar(); await req(jar2, '/admin/login')
  r = await req(jar2, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  check('require_2fa.login_blocked', r.s === 403 && r.j && r.j.error && r.j.error.code === '2fa_required', r.t.slice(0, 200))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.require_2fa': 'off' } } })

  // Market review workflow
  r = await req(admin, '/api/v1/market/center/entries', { body: { id: 'sample-review-plugin', kind: 'plugin', name: 'Sample Review Plugin', version: '1.0.0', author: 'tester', description: 'review flow', status: 'pending' } })
  check('market.create_pending', r.s === 200 || r.s === 201, r.t.slice(0, 200))
  r = await req(admin, '/api/v1/market/center/admin/review')
  check('market.review_queue', r.s === 200 && Array.isArray(r.j && r.j.items) && r.j.items.some((x) => x.id === 'sample-review-plugin'), r.t.slice(0, 220))
  r = await req(admin, '/api/v1/market/center/entries/sample-review-plugin/review', { body: { approve: true, note: 'ok' } })
  check('market.review_approve', r.s === 200 && r.j && r.j.status === 'active', r.t.slice(0, 200))
  r = await req(admin, '/api/v1/market/center/entries', { body: { id: 'sample-reject-plugin', kind: 'plugin', name: 'Sample Reject Plugin', version: '1.0.0', author: 'tester', description: 'review flow', status: 'pending' } })
  r = await req(admin, '/api/v1/market/center/entries/sample-reject-plugin/review', { body: { approve: false, note: 'rejected' } })
  check('market.review_reject', r.s === 200 && r.j && r.j.status === 'rejected', r.t.slice(0, 200))
  await req(admin, '/api/v1/market/center/entries/sample-review-plugin', { method: 'DELETE' })
  await req(admin, '/api/v1/market/center/entries/sample-reject-plugin', { method: 'DELETE' })

  // Reset security-ish settings
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.ldap_enabled': '0', 'security.require_2fa': 'off' } } })
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
