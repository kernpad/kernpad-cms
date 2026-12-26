const fs = require('fs')
const base = 'http://127.0.0.1:8080'
const jar = {}
let csrf = ''

async function call(method, path, body, headers = {}) {
  const h = { ...headers }
  const ck = Object.entries(jar).map(([k, v]) => k + '=' + v).join('; ')
  if (ck) h.cookie = ck
  if (csrf && method !== 'GET') h['X-CSRF-Token'] = csrf
  const r = await fetch(base + path, { method, headers: h, body, redirect: 'manual' })
  for (const c of r.headers.getSetCookie()) {
    const pair = c.split(';')[0]
    const i = pair.indexOf('=')
    if (i > 0) { jar[pair.slice(0, i)] = pair.slice(i + 1); if (pair.startsWith('kp_csrf=')) csrf = pair.slice(i + 1) }
  }
  const text = await r.text()
  let json = null
  try { json = JSON.parse(text) } catch {}
  return { status: r.status, json, text }
}

async function upload(path, file) {
  const fd = new FormData()
  fd.set('file', new Blob([fs.readFileSync(file)], { type: 'application/zip' }), 'p.kpkg')
  return call('POST', '/api/v1/plugins/install', fd)
}

;(async () => {
  const login = await call('POST', '/api/v1/auth/login', JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }), { 'Content-Type': 'application/json' })
  console.log('login', login.status)
  // wrong trust key: signature must be rejected
  let r = await call('PUT', '/api/v1/settings', JSON.stringify({ settings: { 'plugins.trust_key': 'd50679727dd61aa048c4694802b846c54ed56b4afafd7d89080bc8a0b9d4e2ad' } }), { 'Content-Type': 'application/json' })
  console.log('set wrong key', r.status)
  await call('DELETE', '/api/v1/plugins/hello-badge')
  r = await upload('/api/v1/plugins/install', 'tmp/hello-badge-signed.kpkg')
  console.log('install with wrong key', r.status, (r.json || {}).error && r.json.error.code)
  // clear key: unsigned/signed accepted but not verified
  r = await call('PUT', '/api/v1/settings', JSON.stringify({ settings: { 'plugins.trust_key': '' } }), { 'Content-Type': 'application/json' })
  console.log('clear key', r.status)
  r = await upload('/api/v1/plugins/install', 'tmp/hello-badge-signed.kpkg')
  const p = r.json || {}
  console.log('install no key', r.status, p.status, p.signature ? 'has-sig' : 'no-sig')
  // unsigned bundled package accepted, status installed
  await call('DELETE', '/api/v1/plugins/hello-badge')
  r = await upload('/api/v1/plugins/install', 'data/plugins/catalog/hello-badge.kpkg')
  const q = r.json || {}
  console.log('install unsigned', r.status, q.status, q.signature ? 'has-sig' : 'no-sig')
})().catch((e) => { console.error('FAIL', e); process.exit(1) })
