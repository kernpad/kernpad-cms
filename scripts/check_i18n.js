const base = 'http://127.0.0.1:8080'
const cookies = new Map()
const ingest = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) cookies.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...cookies].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => cookies.get('kp_csrf')
;(async () => {
  let r = await fetch(base + '/admin/login'); ingest(r)
  r = await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) }); ingest(r)
  const set = (v) => fetch(base + '/api/v1/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, body: JSON.stringify({ settings: { 'site.language': v } }) })
  console.log('set en', (await set('en-US')).status)
  let h = await (await fetch(base + '/search')).text()
  console.log('search en:', h.includes('Search'), h.includes('Trending'), h.includes('lang="en"'))
  const e = await (await fetch(base + '/no-such-page')).text()
  console.log('404 en:', e.includes('Back home'))
  console.log('restore', (await set('zh-CN')).status)
  h = await (await fetch(base + '/search')).text()
  console.log('search zh:', h.includes('搜索'), h.includes('lang="zh-CN"'))
})()
