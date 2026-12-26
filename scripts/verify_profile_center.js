// Profile center verification: update/validation/email/avatar clearing,
// avatar_url resolution, password change session semantics, audit entries.
const base = process.env.KP_BASE || 'http://127.0.0.1:18132'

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
  const body = opts.form || (opts.body !== undefined ? JSON.stringify(opts.body) : undefined)
  const r = await fetch(base + p, { method: opts.method || (body !== undefined ? 'POST' : 'GET'), headers, body, redirect: 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') {
  console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : ''))
  if (!cond) process.exitCode = 1
}
async function login(username, password) {
  const jar = new Jar(); await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username, password } })
  if (r.s !== 200) throw new Error('login failed ' + r.s + ' ' + r.t.slice(0, 200))
  return jar
}
async function main() {
  // ensure installed
  let r = await req(null, '/api/v1/install/status')
  if (!(r.j && r.j.installed)) {
    r = await req(null, '/api/v1/install', { body: { site_title: 'Kernpad', username: 'admin', email: 'admin@example.com', password: 'Kernpad@2026', sample: true } })
    if (r.s !== 200) throw new Error('install failed ' + r.s + ' ' + r.t.slice(0, 200))
  }
  const admin = await login('admin', 'Kernpad@2026')
  const second = await login('admin', 'Kernpad@2026')

  r = await req(admin, '/api/v1/me')
  const me0 = r.j && r.j.user || {}
  check('me.avatar_url_field', r.s === 200 && (me0.avatar_url === undefined || typeof me0.avatar_url === 'string'), JSON.stringify(me0).slice(0, 180))
  const original = { display_name: me0.display_name || '', bio: me0.bio || '', email: me0.email || '', avatar_media_id: me0.avatar_media_id || '' }

  // duplicate email validation: create helper user if needed
  const helperName = 'profiletest' + (Date.now() % 100000)
  r = await req(admin, '/api/v1/users', { body: { username: helperName, email: helperName + '@example.com', password: 'Profile@2026', role: 'editor' } })
  const helperId = r.j && r.j.id

  r = await req(admin, '/api/v1/profile', { method: 'PUT', body: { display_name: '测试管理员', bio: '个人中心验证', email: helperName + '@example.com' } })
  check('profile.update_duplicate_email_rejected', r.s === 409 && r.j && r.j.error && r.j.error.code === 'email_taken', r.s + ' ' + r.t.slice(0, 120))

  r = await req(admin, '/api/v1/profile', { method: 'PUT', body: { email: 'not-an-email' } })
  check('profile.update_bad_email_rejected', r.s === 400, r.s + ' ' + r.t.slice(0, 120))

  r = await req(admin, '/api/v1/profile', { method: 'PUT', body: { display_name: '   ' } })
  check('profile.update_empty_name_rejected', r.s === 400, r.s + ' ' + r.t.slice(0, 120))

  // upload tiny PNG via media API
  const png = Uint8Array.from(Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64'))
  const fd = new FormData()
  fd.append('file', new Blob([png], { type: 'image/png' }), 'profile-avatar.png')
  r = await req(admin, '/api/v1/media', { form: fd })
  const mediaId = r.j && r.j.id
  check('media.upload_for_avatar', r.s === 201 && !!mediaId, r.s + ' ' + r.t.slice(0, 160))

  r = await req(admin, '/api/v1/profile', { method: 'PUT', body: { display_name: '测试管理员', bio: '个人中心验证', email: '', avatar_media_id: mediaId } })
  const updated = r.j || {}
  check('profile.update_success', r.s === 200 && updated.display_name === '测试管理员' && updated.avatar_url && String(updated.avatar_url).includes('/media/'), r.s + ' ' + r.t.slice(0, 180))
  r = await req(admin, '/api/v1/me')
  const me1 = r.j && r.j.user || {}
  check('me.clear_email_and_resolve_avatar', r.s === 200 && me1.email === '' && me1.avatar_media_id === mediaId && String(me1.avatar_url || '').includes('/media/'), r.s + ' ' + JSON.stringify(me1).slice(0, 220))

  // Nonexistent avatar rejected
  r = await req(admin, '/api/v1/profile', { method: 'PUT', body: { avatar_media_id: 'does-not-exist' } })
  check('profile.update_bad_avatar_rejected', r.s === 400, r.s + ' ' + r.t.slice(0, 120))

  // Clear avatar and restore original text fields
  r = await req(admin, '/api/v1/profile', { method: 'PUT', body: { display_name: original.display_name || 'admin', bio: original.bio || '', email: original.email || '', avatar_media_id: '' } })
  const cleared = r.j || {}
  check('profile.clear_avatar', r.s === 200 && (cleared.avatar_media_id === '' || cleared.avatar_media_id == null) && (cleared.avatar_url === '' || cleared.avatar_url == null), r.s + ' ' + r.t.slice(0, 140))

  // Password change retains current session, drops other session
  r = await req(admin, '/api/v1/profile/password', { method: 'PUT', body: { old_password: 'wrong-password', password: 'NewPass@2026' } })
  check('password.bad_old_rejected', r.s === 400, String(r.s))
  r = await req(admin, '/api/v1/profile/password', { method: 'PUT', body: { old_password: 'Kernpad@2026', password: 'short' } })
  check('password.too_short_rejected', r.s === 400, String(r.s))
  r = await req(admin, '/api/v1/profile/password', { method: 'PUT', body: { old_password: 'Kernpad@2026', password: 'NewPass@2026' } })
  check('password.change_ok', r.s === 200 && r.j && r.j.ok === true, r.s + ' ' + r.t.slice(0, 120))
  r = await req(admin, '/api/v1/me')
  check('password.current_session_retained', r.s === 200, String(r.s))
  r = await req(second, '/api/v1/me')
  check('password.other_session_revoked', r.s === 401, String(r.s))
  r = await req(null, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  check('password.old_password_rejected', r.s === 401, String(r.s))
  const adminNew = await login('admin', 'NewPass@2026')
  r = await req(adminNew, '/api/v1/me')
  check('password.new_password_login', r.s === 200, String(r.s))
  // restore default password for subsequent tests
  r = await req(adminNew, '/api/v1/profile/password', { method: 'PUT', body: { old_password: 'NewPass@2026', password: 'Kernpad@2026' } })
  check('password.restore_default', r.s === 200, String(r.s))

  // Audit entries exist in audit log listing
  r = await req(adminNew, '/api/v1/ops/audit?limit=200')
  let auditText = r.t || ''
  check('audit.profile_actions', r.s === 200 && auditText.includes('profile.update') && auditText.includes('profile.password'), r.s + ' ' + auditText.slice(0, 160))

  // Cleanup helper user and media
  if (helperId) await req(adminNew, '/api/v1/users/' + helperId, { method: 'DELETE' })
  if (mediaId) await req(adminNew, '/api/v1/media/' + mediaId, { method: 'DELETE' })
  console.log('DONE profile verification')
}
main().catch(e => { console.error('ERROR', e && e.stack || String(e)); process.exit(1) })
