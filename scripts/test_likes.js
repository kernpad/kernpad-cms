const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')

;(async () => {
  await fetch(base + '/admin/login').then(ih)
  await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': c.get('kp_csrf') }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) }).then(ih)
  const j = await (await fetch(base + '/api/v1/comments?status=approved&size=5', { headers: { Cookie: ck() } })).json()
  const it = (j.items || [])[0]
  console.log('comment', it && it.id, it && it.content_id)
  const like = async () => { const r = await fetch(base + '/comment/' + it.id + '/like', { method: 'POST' }); return [r.status, await r.text()] }
  console.log('like1', await like())
  console.log('like2', await like())
  const page = await (await fetch(base + '/posts/hello-world')).text()
  console.log('button', page.includes('comment-like'))
  const m = page.match(/like-count">(\d+)</)
  console.log('count', m && m[1])
  console.log('all counts', [...page.matchAll(/like-count">(\d+)</g)].map((x) => x[1]).join(','))
})()
