const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => c.get('kp_csrf')

;(async () => {
  await fetch(base + '/admin/login').then(ih)
  await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) }).then(ih)
  const set = async (v) => fetch(base + '/api/v1/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, body: JSON.stringify({ settings: { 'seo.permalink_mode': v } }) })
  console.log('set id', (await set('id')).status)
  const sm = await (await fetch(base + '/sitemap.xml')).text()
  const id = (sm.match(/\/posts\/([A-Z0-9]{26})</) || [])[1]
  const page = await (await fetch(base + '/posts/' + id)).text()
  const can = (page.match(/rel="canonical" href="([^"]+)"/) || [])[1]
  console.log('id', id)
  console.log('canonical', can)
  console.log('canonical ok', can && can.endsWith('/posts/' + id))
  console.log('reset', (await set('slug')).status)
})()
