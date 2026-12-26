const fs = require('fs')
const base = process.argv[2] || 'http://127.0.0.1:8080'
const pub = process.argv[3]
const pkgPath = process.argv[4]
let cookie = ''
const jar = {}
let csrf = ''

async function call(method, path, body, headers = {}) {
  const h = { ...headers }
  const ck = Object.entries(jar).map(([k,v])=>k+'='+v).join('; '); if (ck) h.cookie = ck
  if (csrf && method !== 'GET') h['X-CSRF-Token'] = csrf
  const r = await fetch(base + path, { method, headers: h, body, redirect: 'manual' })
  const set = r.headers.getSetCookie ? r.headers.getSetCookie() : []
  for (const c of set) {
    const pair = c.split(';')[0]; const i = pair.indexOf('='); if (i>0) { jar[pair.slice(0,i)] = pair.slice(i+1); if (pair.startsWith('kp_csrf=')) csrf = pair.slice(i+1) }
  }
  const text = await r.text()
  let json = null
  try { json = JSON.parse(text) } catch {}
  return { status: r.status, json, text, location: r.headers.get('location') }
}

;(async () => {
  // install
  const g = await call('GET', '/install')
  if (g.status === 200) {
    const fd = new FormData()
    fd.set('csrf', csrf)
    fd.set('site_title', 'Kernpad Notes')
    fd.set('username', 'admin')
    fd.set('email', 'admin@kernpad.local')
    fd.set('password', 'Kernpad@2026')
    fd.set('sample', 'on')
    const r = await call('POST', '/install', fd)
    console.log('install', r.status, r.location || '', r.text.replace(/<[^>]+>/g,' ').replace(/\s+/g,' ').slice(-260))
  }
  const login = await call('POST', '/api/v1/auth/login', JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }), { 'Content-Type': 'application/json' })
  console.log('login', login.status)
  const set = await call('PUT', '/api/v1/settings', JSON.stringify({ settings: { 'site.title': 'Kernpad 笔记', 'plugins.trust_key': pub } }), { 'Content-Type': 'application/json' })
  console.log('trust_key', set.status, set.json && set.json.saved)

  const buf = fs.readFileSync(pkgPath)
  const fd = new FormData()
  fd.set('file', new Blob([buf], { type: 'application/zip' }), 'signed.kpkg')
  const inst = await call('POST', '/api/v1/plugins/install', fd)
  console.log('install_plugin', inst.status, inst.text.slice(0, 300))

  const list = await call('GET', '/api/v1/plugins')
  const items = (list.json || {}).items || []
  const badge = items.find((p) => p.id === 'hello-badge')
  console.log('status', badge && badge.status, 'signature', badge && badge.signature)
  console.log('badge_enabled', badge && badge.enabled)
})().catch((e) => { console.error('FAIL', e); process.exit(1) })
