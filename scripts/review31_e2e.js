const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => c.get('kp_csrf')
async function login(u, p) {
  c.clear()
  let r = await fetch(base + '/admin/login')
  ih(r)
  r = await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: u, password: p }) })
  ih(r)
  return r.status
}
const post = async (path, body) => {
  const r = await fetch(base + path, { method: 'POST', headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, body: JSON.stringify(body || {}) })
  return { status: r.status, text: await r.text() }
}
const get = async (path) => {
  const r = await fetch(base + path, { headers: { Cookie: ck() } })
  return { status: r.status, text: await r.text() }
}
;(async () => {
  console.log('admin login', await login('admin', 'Kernpad@2026'))
  console.log('reset', (await post('/api/v1/roles/reset')).status)
  const rolesBody = (await get('/api/v1/roles')).text
  console.log('roles has overrides key', rolesBody.slice(0, 160))

  const uname = 'reviewer' + Date.now().toString().slice(-4)
  let r = await post('/api/v1/users', { username: uname, email: uname + '@example.com', password: 'Review@2026', role: 'author' })
  console.log('create author', r.status)
  console.log('author login', await login(uname, 'Review@2026'))
  r = await post('/api/v1/content', { type: 'post', title: 'Review draft ' + uname, content_raw: 'Draft body for review.', status: 'draft' })
  const obj = JSON.parse(r.text || '{}')
  const id = obj.id || (obj.item && obj.item.id)
  console.log('draft', r.status, id)
  console.log('submit', (await post('/api/v1/content/' + id + '/submit-review')).status)

  console.log('admin login', await login('admin', 'Kernpad@2026'))
  const put = async (path, body) => {
    const r = await fetch(base + path, { method: 'PUT', headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, body: JSON.stringify(body) })
    return r.status
  }
  console.log('enable workflow', await put('/api/v1/settings', { settings: { 'workflow.enabled': '1' } }))
  console.log('author login again', await login(uname, 'Review@2026'))
  console.log('submit again', (await post('/api/v1/content/' + id + '/submit-review')).status)
  console.log('admin login', await login('admin', 'Kernpad@2026'))
  const raw = await get('/api/v1/content/review?limit=50')
  console.log('review raw', raw.status, raw.text.slice(0, 240))
  const list = JSON.parse(raw.text)
  console.log('queue total', list.total, 'items', (list.items || []).length)
  const ids = (list.items || []).map((x) => x.content_id)
  if (ids.length) {
    const b = await post('/api/v1/content/review/approve', { ids })
    console.log('batch', b.status, b.text.slice(0, 200))
  }
  console.log('queue after', JSON.parse((await get('/api/v1/content/review')).text).total)
  const doc = JSON.parse((await get('/api/v1/content/' + id)).text)
  console.log('status now', doc.item ? doc.item.status : doc.status)
})().catch((e) => { console.error('ERR', e.message); process.exit(1) })
