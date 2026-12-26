const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => c.get('kp_csrf')

;(async () => {
  await fetch(base + '/admin/login').then(ih)
  await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) }).then(ih)
  const post = async (p, b) => { const r = await fetch(base + p, { method: 'POST', headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, body: JSON.stringify(b || {}) }); return [r.status, (await r.text()).slice(0, 120)] }
  console.log('incremental no storage', await post('/api/v1/ops/backups/remote/incremental'))
  console.log('manifests no storage', await post('/api/v1/ops/backups/remote/manifest/fetch', { key: 'x/y.json' }))
})()
