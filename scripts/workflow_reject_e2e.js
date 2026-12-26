const BASE = 'http://127.0.0.1:8080'
function jar() {
  const c = new Map()
  return {
    store(r) {
      const raw = r.headers.getSetCookie ? r.headers.getSetCookie() : []
      for (const line of raw) {
        const [p] = line.split(';')
        const i = p.indexOf('=')
        if (i > 0) c.set(p.slice(0, i), p.slice(i + 1))
      }
    },
    cookie() { return [...c].map(([k, v]) => k + '=' + v).join('; ') },
    csrf() { return c.get('kp_csrf') || '' }
  }
}
async function login(username, password) {
  const j = jar()
  j.store(await fetch(BASE + '/admin/login'))
  const r = await fetch(BASE + '/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': j.csrf() },
    body: JSON.stringify({ username, password })
  })
  j.store(r)
  if (!r.ok) throw new Error('login ' + username + ' ' + r.status)
  return j
}
async function call(j, path, { method = 'GET', body } = {}) {
  const headers = { Cookie: j.cookie(), 'X-CSRF-Token': j.csrf() }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const r = await fetch(BASE + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  const text = await r.text()
  let data
  try { data = JSON.parse(text) } catch { data = text }
  return { status: r.status, data }
}
;(async () => {
  const admin = await login('admin', 'Kernpad@2026')
  const editor = await login('editor_test', 'Editor@12345')
  const created = await call(editor, '/api/v1/content', {
    method: 'POST',
    body: { type: 'post', title: '驳回联调稿 ' + Date.now(), content_raw: '## 待驳回\n\n请驳回我。', status: 'draft' }
  })
  const id = created.data.id
  console.log('draft', created.status, id)
  console.log('submit', (await call(editor, `/api/v1/content/${id}/submit-review`, { method: 'POST', body: { note: '看看这段' } })).status)
  const rejected = await call(admin, `/api/v1/content/${id}/reject`, { method: 'POST', body: { note: '第二节需要数据来源' } })
  console.log('reject', rejected.status, JSON.stringify(rejected.data))
  const after = await call(admin, `/api/v1/content/${id}`)
  console.log('after status', after.data.status)
  const queue = await call(admin, '/api/v1/content/review')
  console.log('queue total', queue.data.total)
  const notes = await call(editor, '/api/v1/notifications?unread=1')
  const hit = (notes.data.items || []).find((n) => n.title.includes('驳回'))
  console.log('editor notified', !!hit, hit && hit.body)
})().catch((e) => { console.error('FAIL', e.message); process.exit(1) })
