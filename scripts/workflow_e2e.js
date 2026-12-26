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
    cookie() {
      return [...c].map(([k, v]) => k + '=' + v).join('; ')
    },
    csrf() {
      return c.get('kp_csrf') || ''
    }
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
  if (!r.ok) throw new Error('login ' + username + ' ' + r.status + ' ' + (await r.text()))
  return j
}

async function call(j, path, { method = 'GET', body } = {}) {
  const headers = { Cookie: j.cookie(), 'X-CSRF-Token': j.csrf() }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const r = await fetch(BASE + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  const text = await r.text()
  let data = null
  try { data = JSON.parse(text) } catch { data = text }
  return { status: r.status, data }
}

;(async () => {
  const admin = await login('admin', 'Kernpad@2026')
  console.log('set workflow', (await call(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'workflow.enabled': '1' } } })).status)

  // 确保 editor 测试账号存在
  let users = await call(admin, '/api/v1/users')
  let editorUser = (users.data.items || []).find((u) => u.username === 'editor_test')
  if (!editorUser) {
    const r = await call(admin, '/api/v1/users', {
      method: 'POST',
      body: { username: 'editor_test', email: 'editor_test@example.com', display_name: '测试编辑', password: 'Editor@12345', role: 'editor' }
    })
    console.log('create editor', r.status, JSON.stringify(r.data).slice(0, 120))
  }

  const editor = await login('editor_test', 'Editor@12345')
  const created = await call(editor, '/api/v1/content', {
    method: 'POST',
    body: { type: 'post', title: '工作流联调稿 ' + Date.now(), content_raw: '## 待审核\n\n这是一篇需要审核的稿子。', status: 'draft' }
  })
  console.log('create draft', created.status, created.data && created.data.id)
  const id = created.data.id
  const submit = await call(editor, `/api/v1/content/${id}/submit-review`, { method: 'POST', body: { note: '请审核排版' } })
  console.log('submit review', submit.status, JSON.stringify(submit.data))

  const queue = await call(admin, '/api/v1/content/review')
  const pending = (queue.data.items || []).find((x) => x.content_id === id)
  console.log('queue total', queue.data.total, 'found', !!pending, 'note', pending && pending.note)

  const approve = await call(admin, `/api/v1/content/${id}/approve`, { method: 'POST' })
  console.log('approve', approve.status, JSON.stringify(approve.data))
  const after = await call(admin, `/api/v1/content/${id}`)
  console.log('after status', after.data.status)
})().catch((e) => { console.error('FAIL', e.message); process.exit(1) })
