import { createServer } from 'node:net'

const base = process.env.KP_BASE || 'http://127.0.0.1:18099'
const captured = []
const smtp = createServer((sock) => {
  sock.write('220 localhost ESMTP\r\n')
  let buf = '', inData = false, data = ''
  sock.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    while (true) {
      if (inData) {
        const idx = buf.indexOf('\r\n.\r\n')
        if (idx < 0) return
        data += buf.slice(0, idx)
        buf = buf.slice(idx + 5)
        captured.push(data)
        inData = false
        data = ''
        sock.write('250 OK\r\n')
        continue
      }
      const idx = buf.indexOf('\r\n')
      if (idx < 0) return
      const line = buf.slice(0, idx)
      buf = buf.slice(idx + 2)
      const up = line.toUpperCase()
      if (up.startsWith('EHLO') || up.startsWith('HELO')) sock.write('250-localhost\r\n250 OK\r\n')
      else if (up.startsWith('MAIL FROM')) sock.write('250 OK\r\n')
      else if (up.startsWith('RCPT TO')) sock.write('250 OK\r\n')
      else if (up === 'DATA') { inData = true; sock.write('354 End data with <CR><LF>.<CR><LF>\r\n') }
      else if (up === 'QUIT') { sock.write('221 Bye\r\n'); sock.end() }
      else sock.write('250 OK\r\n')
    }
  })
  sock.on('error', () => {})
})
await new Promise((res) => smtp.listen(2525, '127.0.0.1', res))

class Jar { constructor() { this.c = new Map() } take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } } header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') } get(n) { return this.c.get(n) } }
async function req(jar, path, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + path, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? (typeof opts.body === 'string' || opts.body instanceof FormData ? opts.body : JSON.stringify(opts.body)) : undefined, redirect: 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : '')); if (!cond) process.exitCode = 1 }
const wait = (ms) => new Promise((r) => setTimeout(r, ms))

async function main() {
  const admin = new Jar(); await req(admin, '/admin/login')
  let r = await req(admin, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  check('admin.login', r.s === 200)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: {
    'mail.enabled': '1', 'mail.host': '127.0.0.1', 'mail.port': '2525', 'mail.tls': 'none', 'mail.username': '', 'mail.password': '', 'mail.from': 'noreply@example.com', 'mail.from_name': 'Kernpad', 'mail.queue': '1',
    'readers.captcha': '0', 'readers.verify_email': '1'
  } } })
  check('settings.save', r.s === 200, r.t.slice(0, 100))
  const email = 'verify' + Date.now() + '@example.com'
  r = await req(null, '/api/v1/reader/register', { body: { email, name: '验证读者', password: 'Verify@2026' } })
  check('register.verify_required', r.s === 201 && r.j && r.j.verification_required === true, r.t.slice(0, 160))
  r = await req(null, '/api/v1/reader/login', { body: { email, password: 'Verify@2026' } })
  check('login.unverified_blocked', r.s === 403 && r.j && r.j.error && r.j.error.code === 'email_unverified', r.t.slice(0, 140))
  for (let i = 0; i < 20 && captured.length === 0; i++) await wait(100)
  check('mail.captured', captured.length === 1, 'count=' + captured.length)
  const m = captured[0] || ''
  let decoded = ''
  const re = /Content-Transfer-Encoding: base64\r\n\r\n([A-Za-z0-9+/=\r\n]+?)\r\n--/g
  for (const mm of m.matchAll(re)) decoded += Buffer.from(mm[1].replace(/\r\n/g, ''), 'base64').toString('utf8')
  const src = decoded || m
  const tok = (src.match(/magic\/verify\?token=([A-Za-z0-9_%.-]+)/) || [])[1]
  check('mail.has_link', !!tok, tok ? 'tokenlen=' + tok.length : src.slice(0, 300))
  if (tok) {
    r = await req(null, '/api/v1/reader/magic/verify?token=' + tok)
    check('verify.redirect', r.s === 302)
    r = await req(null, '/api/v1/reader/login', { body: { email, password: 'Verify@2026' } })
    check('login.after_verify', r.s === 200, r.t.slice(0, 120))
  }
  captured.length = 0
  r = await req(null, '/api/v1/reader/resend-verify', { body: { email } })
  check('resend.generic', r.s === 200, r.t.slice(0, 120))
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'mail.enabled': '0', 'readers.verify_email': '0', 'readers.captcha': '1' } } })
  smtp.close()
}
main().catch((e) => { console.error(e); process.exit(1) })
