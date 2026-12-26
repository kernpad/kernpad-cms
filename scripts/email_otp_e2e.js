const fs = require('fs')
const path = require('path')

const base = 'http://127.0.0.1:8080'
const jar = new Map()
const LOG = path.join(__dirname, '..', 'data', 'smtp-sink.log')

function absorb(res) {
  const raw = res.headers.getSetCookie ? res.headers.getSetCookie() : []
  for (const line of raw) {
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
  let json = null
  try { json = JSON.parse(text) } catch {}
  return { status: res.status, json, text }
}

function extractCode() {
  const raw = fs.existsSync(LOG) ? fs.readFileSync(LOG, 'utf8') : ''
  const parts = []
  for (const line of raw.split(/\r?\n/)) {
    if (/^[A-Za-z0-9+/=]{24,}$/.test(line)) {
      try { parts.push(Buffer.from(line, 'base64').toString('utf8')) } catch {}
    }
  }
  const all = parts.join('\n') + '\n' + raw
  let m = all.match(/验证码[^0-9]{0,16}(\d{6})/)
  if (!m) m = all.match(/(?:code|Code)[^0-9]{0,16}(\d{6})/)
  if (!m) m = all.match(/\b(\d{6})\b/)
  return m ? m[1] : ''
}

;(async () => {
  fs.writeFileSync(LOG, '', 'utf8')
  let r = await req('GET', '/admin/login')
  r = await req('POST', '/api/v1/auth/login', { username: 'admin', password: 'Kernpad@2026' })
  console.log('login', r.status)

  r = await req('PUT', '/api/v1/settings', {
    settings: {
      'mail.enabled': '1',
      'mail.host': '127.0.0.1',
      'mail.port': process.env.SMTP_PORT || '2525',
      'mail.from': 'no-reply@kernpad.local',
      'mail.tls': 'none',
      'mail.username': '',
      'mail.password': '',
      'security.email_otp': '1'
    }
  })
  console.log('mail settings', r.status)

  r = await req('POST', '/api/v1/auth/logout')
  console.log('logout', r.status)

  r = await req('POST', '/api/v1/auth/login', { username: 'admin', password: 'Kernpad@2026' })
  console.log('challenge', r.status, r.json && r.json.method)

  await new Promise((resolve) => setTimeout(resolve, 1200))
  const code = extractCode()
  console.log('code found', !!code, code)
  if (!code) process.exit(2)

  r = await req('POST', '/api/v1/auth/login', { username: 'admin', password: 'Kernpad@2026', code })
  console.log('verify', r.status, r.json && r.json.user && r.json.user.username)

  r = await req('PUT', '/api/v1/settings', { settings: { 'security.email_otp': '0', 'mail.enabled': '0' } })
  console.log('restore', r.status)
})().catch((e) => { console.error(e); process.exit(1) })
