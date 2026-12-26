const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => c.get('kp_csrf')

;(async () => {
  await fetch(base + '/admin/login').then(ih)
  await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) }).then(ih)
  const set = async (v) => fetch(base + '/api/v1/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, body: JSON.stringify({ settings: { 'seo.permalink_mode': v } }) })

  const sm = await (await fetch(base + '/sitemap.xml')).text()
  console.log('image ns', sm.includes('sitemap-image'))
  console.log('image loc', (sm.match(/<image:loc>([^<]+)</) || [])[1])

  console.log('set id', (await set('id')).status)
  const home = await (await fetch(base + '/')).text()
  const ids = [...home.matchAll(/href="\/posts\/([A-Z0-9]{26})"/g)].length
  const slugs = [...home.matchAll(/href="\/posts\/([a-z0-9-]+)"/g)].length
  console.log('home id links', ids, 'slug links', slugs)
  console.log('reset', (await set('slug')).status)
})()
