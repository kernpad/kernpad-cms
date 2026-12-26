const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => c.get('kp_csrf')

;(async () => {
  await fetch(base + '/admin/login').then(ih)
  await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) }).then(ih)
  const r = await fetch(base + '/api/v1/content', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() },
    body: JSON.stringify({
      type: 'post', title: 'Sitemap body image test', status: 'published',
      content_raw: '![shot](https://cdn.example.com/a.jpg)\n\n<img src="/media/2026/12/x.png">'
    })
  })
  const d = await r.json()
  console.log('created', r.status, d.id)
  const sm = await (await fetch(base + '/sitemap.xml')).text()
  console.log('image locs', [...sm.matchAll(/<image:loc>/g)].length)
  console.log([...sm.matchAll(/<image:loc>([^<]+)</g)].map((m) => m[1]))
  const del = await fetch(base + '/api/v1/content/' + d.id + '?purge=1', { method: 'DELETE', headers: { Cookie: ck(), 'X-CSRF-Token': csrf() } })
  console.log('purge', del.status)
})()
