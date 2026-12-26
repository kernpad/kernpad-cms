const base = process.env.KP_BASE || 'http://127.0.0.1:18121'
const ts = Date.now()
class Jar {
  constructor () { this.c = new Map() }
  take (r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header () { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get (n) { return this.c.get(n) }
}
async function req (jar, p, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  let body = opts.body
  if (body instanceof URLSearchParams) body = body.toString()
  else if (body !== undefined && !(body instanceof FormData) && typeof body !== 'string') body = JSON.stringify(body)
  const r = await fetch(base + p, { method: opts.method || (body !== undefined ? 'POST' : 'GET'), headers, body, redirect: 'manual' })
  if (jar) jar.take(r)
  const t = await r.text(); let j = null; try { j = JSON.parse(t) } catch {}
  return { s: r.status, j, t }
}
function check (name, cond, extra = '') {
  console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra !== '' ? ' ' + String(extra).slice(0, 240) : ''))
  if (!cond) process.exitCode = 1
}
;(async () => {
  const jar = new Jar()
  await req(jar, '/admin/login')
  let r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  check('login', r.s === 200, r.t.slice(0, 120))

  const before = (await req(jar, '/api/v1/content/summary')).j || {}
  check('summary.keys', ['posts', 'pages', 'trash', 'media', 'category', 'tag', 'series', 'taxonomy'].every(k => typeof before[k] === 'number'), JSON.stringify(before))

  const tag = (await req(jar, '/api/v1/taxonomy', { body: { kind: 'tag', name: '内容测试标签' + ts, slug: 'content-tag-' + ts } })).j
  const cat = (await req(jar, '/api/v1/taxonomy', { body: { kind: 'category', name: '内容测试分类' + ts, slug: 'content-cat-' + ts } })).j
  check('taxonomy.create', !!tag?.id && !!cat?.id)

  const mk = async (body) => (await req(jar, '/api/v1/content', { body })).j
  const pub = await mk({ type: 'post', title: '发布文章 ' + ts, slug: 'pub-' + ts, content_raw: 'hello', status: 'published', tag_ids: [tag.id], category_ids: [cat.id] })
  const draft = await mk({ type: 'post', title: '草稿文章 ' + ts, slug: 'draft-' + ts, content_raw: 'draft', status: 'draft' })
  const trash = await mk({ type: 'post', title: '回收站文章 ' + ts, slug: 'trash-' + ts, content_raw: 'trash', status: 'published' })
  const page = await mk({ type: 'page', title: '内容测试页面 ' + ts, slug: 'page-' + ts, content_raw: 'page', status: 'published' })
  check('content.create', !!pub?.id && !!draft?.id && !!trash?.id && !!page?.id)
  r = await req(jar, '/api/v1/content/' + trash.id, { method: 'DELETE' })
  check('content.trash', r.s === 200, r.s)

  const after = (await req(jar, '/api/v1/content/summary')).j || {}
  console.log('summary', JSON.stringify(before), '->', JSON.stringify(after))
  check('summary.posts+2', after.posts === before.posts + 2, after.posts - before.posts)
  check('summary.pages+1', after.pages === before.pages + 1)
  check('summary.trash+1', after.trash === before.trash + 1)
  check('summary.taxonomy+2', after.taxonomy === before.taxonomy + 2)
  check('summary.tag+1', after.tag === before.tag + 1)
  check('summary.category+1', after.category === before.category + 1)

  let list = (await req(jar, '/api/v1/content?trash=1&size=100')).j || {}
  const trashItems = list.items || []
  check('trash.list_only_trash', trashItems.length === after.trash && trashItems.every(x => x.status === 'trash'), trashItems.map(x => x.status).join(','))
  list = (await req(jar, '/api/v1/content?status=trash&size=100')).j || {}
  check('status.trash_only_trash', (list.items || []).every(x => x.status === 'trash'))

  list = (await req(jar, '/api/v1/content?type=post&size=100')).j || {}
  const postItems = list.items || []
  check('post.list_no_trash', postItems.some(x => x.id === pub.id) && postItems.some(x => x.id === draft.id) && !postItems.some(x => x.id === trash.id))
  list = (await req(jar, '/api/v1/content?type=page&size=100')).j || {}
  check('page.list', (list.items || []).some(x => x.id === page.id))
  list = (await req(jar, '/api/v1/content?type=post&taxonomy=' + tag.id + '&size=100')).j || {}
  check('taxonomy.filter', (list.items || []).some(x => x.id === pub.id) && !(list.items || []).some(x => x.id === draft.id), (list.items || []).length)
  // cleanup
  r = await req(jar, '/api/v1/content/trash/' + trash.id, { method: 'DELETE' })
  if (r.s !== 200 && r.s !== 204) r = await req(jar, '/api/v1/content/' + trash.id + '?purge=true', { method: 'DELETE' })
  await req(jar, '/api/v1/content/' + pub.id, { method: 'DELETE' })
  await req(jar, '/api/v1/content/' + draft.id, { method: 'DELETE' })
  await req(jar, '/api/v1/content/' + page.id, { method: 'DELETE' })
  await req(jar, '/api/v1/taxonomy/' + tag.id, { method: 'DELETE' })
  await req(jar, '/api/v1/taxonomy/' + cat.id, { method: 'DELETE' })
})()
