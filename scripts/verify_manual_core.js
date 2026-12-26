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
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body, redirect: opts.redirect || 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check (name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + String(extra).slice(0, 200) : '')); if (!cond) process.exitCode = 1 }
async function adminJar () {
  const jar = new Jar(); await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 160))
  return jar
}
async function main () {
  const admin = await adminJar()
  // public pages & headers
  let r = await req(null, '/')
  check('home.200', r.s === 200)
  check('headers.csp', !!r.h.get('content-security-policy'))
  check('headers.nosniff', r.h.get('x-content-type-options') === 'nosniff')
  for (const p of ['/search?q=Kernpad', '/sitemap.xml', '/feed.xml', '/robots.txt', '/privacy', '/forms', '/reader/register', '/reader/login', '/admin/']) {
    r = await req(null, p)
    check('page' + p, r.s === 200, r.s)
  }
  r = await req(null, '/__no_such_page_' + ts)
  check('notfound.404', r.s === 404, r.s)
  r = await req(null, '/api/v1/media')
  check('unauth.media.401', r.s === 401)
  r = await req(null, '/api/v1/ops/observability')
  check('unauth.observability.401', r.s === 401)

  // taxonomy CRUD
  r = await req(admin, '/api/v1/taxonomy', { body: { kind: 'category', name: 'QA分类' + ts, slug: 'qa-cat-' + ts, description: 'd1' } })
  let tid = r.j && (r.j.id || r.j.item && r.j.item.id)
  check('taxonomy.create', (r.s === 200 || r.s === 201) && !!tid, r.t.slice(0, 160))
  r = await req(admin, '/api/v1/taxonomy?kind=category')
  check('taxonomy.list', r.s === 200 && Array.isArray(r.j.items) && r.j.items.some(x => x.id === tid))
  r = await req(admin, '/api/v1/taxonomy/' + tid, { method: 'PUT', body: { kind: 'category', name: 'QA分类' + ts, slug: 'qa-cat-' + ts, description: 'd2' } })
  check('taxonomy.update', r.s === 200, r.t.slice(0, 120))

  // media upload/fetch/alt/delete
  const png = require('fs').readFileSync('assets/brand/icon-180.png')
  const fd = new FormData(); fd.append('file', new Blob([png], { type: 'image/png' }), 'qa-' + ts + '.png'); fd.append('alt', 'QA 图片')
  r = await req(admin, '/api/v1/media', { body: fd })
  const media = r.j && (r.j.media || r.j.item || r.j)
  let mid = media && (media.id || media.ID); let murl = media && (media.url || media.URL)
  check('media.upload', (r.s === 200 || r.s === 201) && !!mid && !!murl, r.t.slice(0, 160))
  if (murl) { r = await req(null, murl); check('media.fetch', r.s === 200 && /^image\//.test(r.h.get('content-type') || ''), r.s + ' ' + r.h.get('content-type')) }
  if (mid) {
    r = await req(admin, '/api/v1/media/' + mid, { method: 'PUT', body: { alt: 'QA alt 2', name: media.name } })
    check('media.update', r.s === 200, r.t.slice(0, 120))
    r = await req(admin, '/api/v1/media/' + mid)
    check('media.detail', r.s === 200 && r.j && (r.j.media ? r.j.media.alt === 'QA alt 2' : r.j.alt === 'QA alt 2'), r.t.slice(0, 120))
  }

  // content create/publish/update/revisions/diff/duplicates
  const slug = 'qa-manual-' + ts
  const title = 'ManualQA' + ts
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title, slug, content_raw: '第一版正文 ' + ts, status: 'published' } })
  const c = r.j && (r.j.id ? r.j : r.j.content || r.j.item)
  const cid = c && c.id
  check('content.create', (r.s === 200 || r.s === 201) && !!cid, r.t.slice(0, 160))
  r = await req(null, '/posts/' + slug)
  check('post.public', r.s === 200 && r.t.includes(title) && r.t.includes('第一版正文'), r.s)
  r = await req(admin, '/api/v1/content/' + cid)
  const cur = r.j && (r.j.content || r.j.item || r.j)
  if (cur) {
    r = await req(admin, '/api/v1/content/' + cid, { method: 'PUT', body: { type: 'post', title: title + ' v2', slug, content_raw: '第二版正文 ' + ts, status: 'published', version: cur.version } })
    check('content.update', r.s === 200, r.t.slice(0, 140))
  } else check('content.update', false, 'no content detail')
  r = await req(admin, '/api/v1/content/' + cid + '/revisions')
  const revs = r.j && r.j.items || []
  check('revisions.list', r.s === 200 && revs.length >= 1, 'count=' + revs.length)
  if (revs.length >= 2) {
    r = await req(admin, '/api/v1/content/' + cid + '/revisions/' + revs[revs.length - 1].id + '/diff?to=' + revs[0].id)
    check('revisions.diff', r.s === 200, r.t.slice(0, 160))
  }
  r = await req(admin, '/api/v1/content/duplicates', { body: { title, content_raw: '第一版正文 ' + ts } })
  check('content.duplicates', r.s === 200 && Array.isArray(r.j && r.j.matches) && r.j.matches.length >= 1, r.t.slice(0, 160))
  r = await req(null, '/search?q=' + encodeURIComponent('ManualQA' + ts))
  check('search.finds_post', r.s === 200 && r.t.includes(title), r.s)

  // comment submit -> approve -> visible -> like requires login
  r = await req(admin, '/api/v1/settings')
  const preComment = (r.j && r.j.settings) || {}
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'comments.like_require_login': '1' } } })
  const form = new URLSearchParams({ content_id: cid, author: 'QA访客', email: 'qacomment' + ts + '@example.com', body: '手动检查评论 ' + ts })
  r = await req(admin, '/comment', { body: form, headers: { 'Content-Type': 'application/x-www-form-urlencoded' } })
  check('comment.submit', r.s === 303 || r.s === 302, r.s + ' ' + (r.h.get('location') || ''))
  r = await req(admin, '/api/v1/comments?status=pending')
  const cmit = r.j && (r.j.items || []).find(x => x.content_id === cid && x.body && x.body.includes('手动检查评论'))
  check('comment.pending', r.s === 200 && !!cmit, r.t.slice(0, 160))
  if (cmit) {
    r = await req(admin, '/api/v1/comments/' + cmit.id + '/status', { method: 'PUT', body: { status: 'approved' } })
    if (r.s === 405) r = await req(admin, '/api/v1/comments/' + cmit.id + '/status', { method: 'POST', body: { status: 'approved' } })
    check('comment.approve', r.s === 200, r.s + ' ' + r.t.slice(0, 120))
    r = await req(null, '/posts/' + slug)
    check('comment.public_visible', r.s === 200 && r.t.includes('手动检查评论 ' + ts), r.s)
    r = await req(null, '/comment/' + cmit.id + '/like', { method: 'POST' })
    check('comment.like_requires_login', r.s === 401, r.s)
  }

  // reader register/login/like/unlike/submission/export/delete
  r = await req(admin, '/api/v1/settings')
  const orig = r.j && r.j.settings || {}
  const readerEmail = 'qareader' + ts + '@example.com'
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'readers.captcha': '0', 'comments.like_require_login': '1' } } })
  check('settings.save_readers', r.s === 200, r.t.slice(0, 120))
  const reader = new Jar(); await req(reader, '/admin/login')
  r = await req(reader, '/api/v1/reader/register', { body: { email: readerEmail, name: 'QA读者', password: 'Reader@12345' } })
  check('reader.register', r.s === 200 || r.s === 201, r.t.slice(0, 160))
  r = await req(reader, '/api/v1/reader/login', { body: { email: readerEmail, password: 'Reader@12345' } })
  check('reader.login', r.s === 200, r.t.slice(0, 120))
  r = await req(reader, '/api/v1/reader/me')
  check('reader.me', r.s === 200 && r.j && r.j.reader && r.j.reader.email === readerEmail, r.t.slice(0, 120))
  if (cmit) {
    r = await req(reader, '/comment/' + cmit.id + '/like', { method: 'POST' })
    check('comment.like_reader', r.s === 200 && r.j && r.j.ok === true, r.s + ' ' + r.t.slice(0, 120))
    r = await req(reader, '/comment/' + cmit.id + '/like', { method: 'DELETE' })
    check('comment.unlike_reader', r.s === 200, r.s + ' ' + r.t.slice(0, 120))
  }
  r = await req(reader, '/api/v1/reader/submissions', { body: { title: 'QA投稿' + ts, content_raw: '投稿正文' } })
  check('reader.submission', r.s === 200 || r.s === 201, r.t.slice(0, 140))
  r = await req(reader, '/api/v1/reader/export')
  check('reader.export', r.s === 200 && r.t.includes(readerEmail), r.s)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'readers.captcha': orig['readers.captcha'] || '1', 'comments.like_require_login': preComment['comments.like_require_login'] || '0' } } })

  // newsletter subscribe + confirm
  r = await req(null, '/api/v1/newsletter/subscribe', { body: { email: 'qasub' + ts + '@example.com' } })
  const link = r.j && (r.j.link || r.j.confirm_url || '')
  check('newsletter.subscribe', r.s === 200 && (r.j.ok === true), r.t.slice(0, 160))
  if (link) { r = await req(null, link.replace(base, '')); check('newsletter.confirm', r.s === 200, r.s) }

  // forms create + public submit + submissions + delete (turn captcha off temporarily)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'forms.captcha': '0' } } })
  r = await req(admin, '/api/v1/forms', { body: { slug: 'qa-form-' + ts, name: 'QA 表单', enabled: true, fields: [{ key: 'name', label: '姓名', type: 'text', required: true }, { key: 'msg', label: '留言', type: 'textarea' }] } })
  const formId = r.j && r.j.item && r.j.item.id
  check('form.create', r.s === 200 && !!formId, r.t.slice(0, 140))
  if (formId) {
    r = await req(null, '/forms/qa-form-' + ts)
    check('form.public', r.s === 200, r.s)
    r = await req(null, '/api/v1/forms/qa-form-' + ts + '/submit', { body: { name: '张三', msg: '你好' } })
    check('form.submit', r.s === 200 || r.s === 201, r.t.slice(0, 140))
    r = await req(admin, '/api/v1/forms/' + formId + '/submissions')
    check('form.submissions', r.s === 200, r.s)
    r = await req(admin, '/api/v1/forms/' + formId, { method: 'DELETE' })
    check('form.delete', r.s === 200, r.s)
  }
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'forms.captcha': orig['forms.captcha'] || '1' } } })

  // roles + users CRUD
  const rid = 'qa-role-' + ts
  r = await req(admin, '/api/v1/roles', { body: { id: rid, name: 'QA角色' + ts, perms: ['content:read:draft'] } })
  check('role.create', r.s === 200 && r.j && r.j.ok !== false, r.t.slice(0, 140))
  if (rid) { r = await req(admin, '/api/v1/roles/' + rid, { method: 'DELETE' }); check('role.delete', r.s === 200 || r.s === 204, r.s) }
  r = await req(admin, '/api/v1/users', { body: { username: 'qauser' + ts, email: 'qauser' + ts + '@example.com', display_name: 'QA User', password: 'User@12345', role: 'author' } })
  const uid = r.j && (r.j.id || r.j.user && r.j.user.id)
  check('user.create', r.s === 200 || r.s === 201, r.t.slice(0, 140))
  if (uid) { r = await req(admin, '/api/v1/users/' + uid, { method: 'DELETE' }); check('user.delete', r.s === 200 || r.s === 204, r.s) }

  // theme switch & restore
  r = await req(admin, '/api/v1/themes')
  const themes = r.j && r.j.items || []
  check('themes.list', r.s === 200 && themes.length >= 2, themes.map(x => x.id).join(','))
  const curTheme = themes.find(x => x.active || x.is_active)
  const other = themes.find(x => !(x.active || x.is_active))
  if (curTheme && other) {
    r = await req(admin, '/api/v1/themes/' + other.id + '/activate', { method: 'POST', body: {} })
    check('theme.activate,' + other.id, r.s === 200, r.t.slice(0, 100))
    r = await req(null, '/')
    check('theme.public_after_switch', r.s === 200)
    r = await req(admin, '/api/v1/themes/' + curTheme.id + '/activate', { method: 'POST', body: {} })
    check('theme.restore', r.s === 200, r.t.slice(0, 100))
  }

  // profile & notifications & audit
  r = await req(admin, '/api/v1/notifications?limit=5')
  check('notifications.list', r.s === 200, r.s)
  r = await req(admin, '/api/v1/ops/audit?page=1&size=5')
  check('audit.list', r.s === 200, r.s)

  // reader delete at end
  r = await req(reader, '/api/v1/reader/delete', { body: { confirm: 'DELETE' } })
  check('reader.delete', r.s === 200, r.t.slice(0, 120))
  r = await req(reader, '/api/v1/reader/login', { body: { email: readerEmail, password: 'Reader@12345' } })
  check('reader.login_after_delete', r.s === 401, r.s)

  // cleanup content + media + taxonomy
  r = await req(admin, '/api/v1/content/' + cid, { method: 'DELETE' })
  check('content.delete', r.s === 200 || r.s === 202 || r.s === 204, r.s)
  if (mid) { r = await req(admin, '/api/v1/media/' + mid, { method: 'DELETE' }); check('media.delete', r.s === 200 || r.s === 204, r.s) }
  if (tid) { r = await req(admin, '/api/v1/taxonomy/' + tid, { method: 'DELETE' }); check('taxonomy.delete', r.s === 200 || r.s === 204, r.s) }
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch(e => { console.error('ERROR', e); process.exit(1) })
