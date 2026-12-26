const fs = require('fs')
const path = require('path')
const base = 'http://127.0.0.1:8080'
const jar = new Map()
const LOG = path.join(__dirname, '..', 'data', 'smtp-sink.log')
function absorb(res) {
  for (const line of (res.headers.getSetCookie ? res.headers.getSetCookie() : [])) {
    const [pair] = line.split(';')
    const i = pair.indexOf('=')
    if (i > 0) jar.set(pair.slice(0, i), pair.slice(i + 1))
  }
}
const cookie = () => [...jar].map(([k, v]) => k + '=' + v).join('; ')
async function req(method, p, body) {
  const headers = { Cookie: cookie() }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && method !== 'HEAD') headers['X-CSRF-Token'] = jar.get('kp_csrf') || ''
  const res = await fetch(base + p, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  absorb(res)
  const text = await res.text()
  return { status: res.status, text, json: (() => { try { return JSON.parse(text) } catch { return null } })() }
}
function codeFromLog() {
  const raw = fs.existsSync(LOG) ? fs.readFileSync(LOG, 'utf8') : ''
  const parts = []
  for (const line of raw.split(/\r?\n/)) {
    if (/^[A-Za-z0-9+/=]{24,}$/.test(line)) {
      try { parts.push(Buffer.from(line, 'base64').toString('utf8')) } catch {}
    }
  }
  const m = parts.join('\n').match(/(\d{6})/)
  return m ? m[1] : ''
}
;(async () => {
  await req('GET', '/admin/login')
  fs.writeFileSync(LOG, '', 'utf8')
  let r = await req('POST', '/api/v1/auth/login', { username: 'admin', password: 'Kernpad@2026' })
  const ch = r.json && r.json.challenge
  console.log('challenge', r.status, r.json && r.json.method)
  if (ch) {
    await new Promise((res) => setTimeout(res, 1200))
    const code = codeFromLog()
    r = await req('POST', '/api/v1/auth/login', { username: 'admin', password: 'Kernpad@2026', code, challenge: ch })
    console.log('verify', r.status)
  }
  r = await req('PUT', '/api/v1/settings', { settings: { 'security.email_otp': '0', 'mail.enabled': '0' } })
  console.log('restore', r.status)
  await req('POST', '/api/v1/auth/logout')
  r = await req('POST', '/api/v1/auth/login', { username: 'admin', password: 'Kernpad@2026' })
  console.log('plain login', r.status, !!(r.json && r.json.user))
})()
