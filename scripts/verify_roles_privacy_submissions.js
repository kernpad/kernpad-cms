const base = process.env.KP_BASE || 'http://127.0.0.1:8080'
class Jar {
  constructor() { this.c = new Map() }
  take(r) {
    for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) {
      const [p] = l.split(';')
      const i = p.indexOf('=')
      if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1))
    }
  }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, path, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  const csrf = jar.get('kp_csrf')
  if (csrf) headers['X-CSRF-Token'] = csrf
  const r = await fetch(base + path, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? (typeof opts.body === 'string' ? opts.body : JSON.stringify(opts.body)) : undefined, redirect: opts.redirect || 'manual' })
  jar.take(r)
  const text = await r.text()
  let json = null
  try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : '')); if (!cond) process.exitCode = 1 }

async function adminJar() {
  const jar = new Jar()
  await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 120))
  return jar
}

async function main() {
  const admin = await adminJar()
  // roles
  let r = await req(admin, '/api/v1/roles')
  check('roles.get', r.s === 200 && Array.isArray(r.j.roles) && r.j.role_names, 'roles=' + (r.j && r.j.roles && r.j.roles.length))
  r = await req(admin, '/api/v1/roles', { body: { id: 'auditor', name: '审计员', description: '只读审计', perms: ['audit:read', 'stats:read'] } })
  check('roles.create', r.s === 200 && r.j && r.j.ok !== false, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/roles')
  check('roles.list-custom', r.j.roles.includes('auditor') && r.j.role_names['auditor'] === '审计员')
  r = await req(admin, '/api/v1/roles/auditor', { method: 'DELETE' })
  check('roles.delete', r.s === 200, r.t.slice(0, 80))
  r = await req(admin, '/api/v1/roles/super_admin', { method: 'DELETE' })
  check('roles.delete-builtin-refused', r.s >= 400)
  // duplicates
  r = await req(admin, '/api/v1/content/duplicates', { body: { title: '你好，世界', content_raw: '你好，世界 这是你的第一篇文章' } })
  check('duplicates', r.s === 200 && Array.isArray(r.j.matches) && r.j.matches.length > 0, 'matches=' + (r.j && r.j.matches ? r.j.matches.length : 0))
  // privacy page
  r = await req(admin, '/privacy')
  check('privacy.page', r.s === 200 && r.t.includes('隐私政策') && r.t.includes('联系我们'), 'len=' + r.t.length)
  // settings keys accepted
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'privacy.cookie_consent': '1', 'privacy.contact_email': 'privacy@kernpad.local', 'security.clamav_addr': '', 'security.clamav_timeout_seconds': '5', 'readers.submissions': '1' } } })
  check('settings.save', r.s === 200, r.t.slice(0, 100))
  // reader register/login
  const reader = new Jar()
  await req(reader, '/api/v1/reader/register')
  const email = 'samplereader' + Date.now().toString().slice(-6) + '@example.com'
  r = await req(reader, '/api/v1/reader/register', { body: { email, name: 'Sample读者', password: 'Reader@2026' } })
  check('reader.register', r.s === 200 || r.s === 201, r.s + ' ' + r.t.slice(0, 100))
  if (r.s !== 200 && r.s !== 201) r = await req(reader, '/api/v1/reader/login', { body: { email, password: 'Reader@2026' } })
  r = await req(reader, '/api/v1/reader/login', { body: { email, password: 'Reader@2026' } })
  check('reader.login', r.s === 200 && reader.get('kp_reader'), r.s)
  // submission create
  r = await req(reader, '/api/v1/reader/submissions', { body: { title: 'Sample 读者投稿', content_raw: '这是一篇读者投稿的正文，等待审核。' } })
  check('submission.create', r.s === 201, r.t.slice(0, 140))
  const subId = r.j && r.j.submission && r.j.submission.id
  r = await req(reader, '/api/v1/reader/submissions')
  check('submission.mine', r.s === 200 && r.j.items.length >= 1 && r.j.items[0].status === 'pending')
  r = await req(admin, '/api/v1/submissions?status=pending')
  check('submission.list-admin', r.s === 200 && r.j.items.some(x => x.id === subId), 'total=' + (r.j && r.j.total))
  // reject then approve another
  r = await req(admin, '/api/v1/submissions/' + subId + '/reject', { body: { note: '请补充配图' } })
  check('submission.reject', r.s === 200, r.t.slice(0, 100))
  r = await req(admin, '/api/v1/submissions/' + subId + '/reject', { body: { note: 'again' } })
  check('submission.reject-conflict', r.s === 409, 's=' + r.s)
  r = await req(reader, '/api/v1/reader/submissions', { body: { title: 'Sample 读者投稿二', content_raw: '第二篇投稿正文。' } })
  const sub2 = r.j && r.j.submission && r.j.submission.id
  r = await req(admin, '/api/v1/submissions/' + sub2 + '/approve', { method: 'POST' })
  check('submission.approve', r.s === 200 && r.j.content_id, r.t.slice(0, 140))
  const newContent = r.j && r.j.content_id
  // reader export
  r = await req(reader, '/api/v1/reader/export', { method: 'GET' })
  check('reader.export', r.s === 200 && r.t.includes(email), r.s)
  // reader delete
  r = await req(reader, '/api/v1/reader/delete', { body: { confirm: 'DELETE' } })
  check('reader.delete', r.s === 200 && r.j.ok === true, r.t.slice(0, 100))
  r = await req(reader, '/api/v1/reader/submissions')
  check('reader.after-delete-401', r.s === 401, 's=' + r.s)
  // restore settings
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'privacy.cookie_consent': '0', 'privacy.contact_email': '', 'readers.submissions': '1' } } })
  // cleanup approved content
  if (newContent) await req(admin, '/api/v1/content/' + newContent + '?purge=1', { method: 'DELETE' })
  if (subId) { /* rejected submission remains for history; fine */ }
  console.log('done')
}
main().catch(e => { console.error('ERROR', e); process.exit(1) })
