// verification: word/side-by-side revision compare + patch export,
// update multi-key settings, 2FA recovery-code regeneration, Chinese token
// search fallback, and extra front-end languages (zh-TW / ja / ko).
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')
const base = process.env.KP_BASE || 'http://127.0.0.1:18108'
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
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : '')); if (!cond) process.exitCode = 1 }
function totp(secret) {
  const b32 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  let bits = ''
  for (const ch of secret.replace(/\s+/g, '').toUpperCase()) bits += b32.indexOf(ch).toString(2).padStart(5, '0')
  const bytes = []
  for (let i = 0; i + 8 <= bits.length; i += 8) bytes.push(parseInt(bits.slice(i, i + 8), 2))
  const key = Buffer.from(bytes)
  const counter = Math.floor(Date.now() / 1000 / 30)
  const buf = Buffer.alloc(8)
  buf.writeUInt32BE(Math.floor(counter / 2 ** 32), 0)
  buf.writeUInt32BE(counter % 2 ** 32, 4)
  const h = crypto.createHmac('sha1', key).update(buf).digest()
  const off = h[h.length - 1] & 0xf
  return ((h.readUInt32BE(off) & 0x7fffffff) % 1000000).toString().padStart(6, '0')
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
  check('install.version', r.s === 200 && r.j && String(r.j.version || '').startsWith('17.0.'), JSON.stringify(r.j || {}))

  // Settings: update key rotation fields persisted
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: {
    'update.pubkey': 'AAAAoldkey',
    'update.prev_pubkey': 'BBBBoldkey',
    'update.pubkeys': 'CCCCkey1, DDDDkey2'
  } } })
  check('settings.update_keys_save', r.s === 200, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/settings')
  check('settings.update_keys_read', r.s === 200 && r.j && r.j.settings &&
    r.j.settings['update.pubkey'] === 'AAAAoldkey' &&
    r.j.settings['update.prev_pubkey'] === 'BBBBoldkey' &&
    String(r.j.settings['update.pubkeys'] || '').includes('DDDDkey2'), JSON.stringify((r.j || {}).settings || {}).slice(0, 160))

  // Revision compare (line + word + side-by-side + unified patch)
  const slug = 'sample-rev-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: {
    type: 'post', title: 'Sample 修订对比演示', slug,
    content_raw: '# 标题\n\n第一行内容\n第二行内容\n搜索词修订测试甲',
    status: 'published'
  } })
  const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
  let cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || 1
  check('content.create', (r.s === 200 || r.s === 201) && !!cid, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/content/' + cid, { method: 'PUT', body: {
    type: 'post', title: 'Sample 修订对比演示（更新）', slug,
    content_raw: '# 标题\n\n第一行内容已修改\n第二行内容\n搜索词修订测试乙\n新增的一行',
    status: 'published', version: cver
  } })
  cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || (cver + 1)
  check('content.update', r.s === 200, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/content/' + cid + '/revisions')
  const revs = (r.j && r.j.items) || []
  check('revisions.list', r.s === 200 && revs.length >= 1, r.t.slice(0, 180))
  const rev = revs.length ? revs[revs.length - 1] : null
  if (rev) {
    r = await req(admin, `/api/v1/content/${cid}/revisions/compare?from=${encodeURIComponent(rev.id)}&to=current`)
    check('revisions.compare', r.s === 200 && r.j &&
      Array.isArray(r.j.lines) && Array.isArray(r.j.side_by_side) &&
      r.j.side_by_side.length > 0 &&
      typeof r.j.unified === 'string' && r.j.unified.includes('@@') &&
      r.j.word_added > 0 && r.j.word_removed > 0 &&
      r.j.added > 0 && r.j.from_version !== undefined && r.j.to_version !== undefined,
      r.t.slice(0, 200))
    r = await req(admin, `/api/v1/content/${cid}/revisions/compare?from=${encodeURIComponent(rev.id)}&to=current&format=patch`)
    check('revisions.patch', r.s === 200 && /text\/plain/.test(r.h.get('content-type') || '') &&
      /attachment; filename=/.test(r.h.get('content-disposition') || '') &&
      r.t.includes('--- ') && r.t.includes('+++ ') && r.t.includes('@@'), r.t.slice(0, 180))
    r = await req(admin, `/api/v1/content/${cid}/revisions/compare?from=${encodeURIComponent(rev.id)}&to=${encodeURIComponent(rev.id)}`)
    check('revisions.compare_same', r.s === 200 && r.j && r.j.added === 0 && r.j.word_added === 0, r.t.slice(0, 160))
  }
  r = await req(admin, `/api/v1/content/${cid}/revisions/compare?from=does-not-exist&to=current`)
  check('revisions.compare_missing_404', r.s === 404, r.t.slice(0, 120))
  r = await req(null, `/api/v1/content/${cid}/revisions/compare?from=${rev ? rev.id : 'x'}`)
  check('revisions.compare_unauth', r.s === 401 || r.s === 403, r.t.slice(0, 120))

  // Chinese token search fallback
  r = await req(null, '/search?q=' + encodeURIComponent('修订测试'))
  check('search.chinese_token', r.s === 200 && r.t.includes('Sample 修订对比演示'), r.t.slice(0, 140))

  // Extra languages
  for (const [lang, word] of [['zh-TW', '搜尋'], ['ja', '検索'], ['ko', '검색']]) {
    await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'site.language': lang } } })
    r = await req(null, '/search?q=kernpad')
    check('i18n.' + lang, r.s === 200 && r.t.includes(word), 'expect ' + word)
  }
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'site.language': 'zh-CN' } } })

  // 2FA recovery code regeneration
  r = await req(admin, '/api/v1/2fa/setup', { body: {} })
  const secret = r.j && r.j.secret
  check('2fa.setup', r.s === 200 && !!secret, r.t.slice(0, 160))
  if (secret) {
    r = await req(admin, '/api/v1/2fa/confirm', { body: { code: totp(secret) } })
    const oldCodes = (r.j && r.j.recovery_codes) || []
    check('2fa.confirm', r.s === 200 && oldCodes.length === 10, r.t.slice(0, 160))
    r = await req(admin, '/api/v1/2fa/recovery/regenerate', { body: { password: 'wrong', code: totp(secret) } })
    check('2fa.regen_bad_password', r.s === 403, r.t.slice(0, 120))
    r = await req(admin, '/api/v1/2fa/recovery/regenerate', { body: { password: 'Kernpad@2026', code: '000000' } })
    check('2fa.regen_bad_code', r.s === 400, r.t.slice(0, 120))
    r = await req(admin, '/api/v1/2fa/recovery/regenerate', { body: { password: 'Kernpad@2026', code: totp(secret) } })
    const newCodes = (r.j && r.j.recovery_codes) || []
    check('2fa.regen_ok', r.s === 200 && newCodes.length === 10 && newCodes.every((c) => !oldCodes.includes(c)), r.t.slice(0, 160))
    r = await req(admin, '/api/v1/2fa/recovery/regenerate', { body: { password: 'Kernpad@2026', code: oldCodes[0] } })
    check('2fa.old_code_invalid', r.s === 400, r.t.slice(0, 120))
    r = await req(admin, '/api/v1/2fa/recovery/regenerate', { body: { password: 'Kernpad@2026', code: newCodes[0] } })
    check('2fa.regen_with_recovery_code', r.s === 200 && r.j && r.j.recovery_codes && r.j.recovery_codes.length === 10, r.t.slice(0, 160))
    r = await req(admin, '/api/v1/2fa/disable', { body: { password: 'Kernpad@2026' } })
    check('2fa.disable_cleanup', r.s === 200, r.t.slice(0, 120))
  }

  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error(e); process.exit(1) })
