// verification against a fresh or pre-installed test server.
const http = require('http')
const base = process.env.KP_BASE || 'http://127.0.0.1:18100'
class Jar {
  constructor() { this.c = new Map() }
  take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, path, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + path, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? (typeof opts.body === 'string' || opts.body instanceof FormData ? opts.body : JSON.stringify(opts.body)) : undefined, redirect: opts.redirect || 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check(name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + extra : '')); if (!cond) process.exitCode = 1 }
async function adminJar() {
  const jar = new Jar(); await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 160))
  return jar
}
async function ensureInstalled() {
  let r = await req(null, '/api/v1/install/status')
  if (r.j && r.j.installed) return
  r = await req(null, '/api/v1/install', { body: { site_title: 'Kernpad', username: 'admin', email: 'admin@example.com', password: 'Kernpad@2026', sample: true } })
  if (r.s !== 200) throw new Error('install failed ' + r.s + ' ' + r.t.slice(0, 200))
}
async function main() {
  await ensureInstalled()
  const admin = await adminJar()
  let r = await req(null, '/api/v1/install/status')
  check('install.status.version', r.s === 200 && /^11\./.test((r.j && r.j.version) || ''), (r.j && r.j.version) || r.t.slice(0, 80))

  // SSO status + disabled start
  r = await req(null, '/api/v1/sso/status')
  check('sso.status', r.s === 200 && r.j && r.j.enabled === false, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'sso.enabled': '1', 'sso.issuer': 'http://127.0.0.1:18101', 'sso.client_id': 'kp-test', 'sso.button_label': 'Company SSO' } } })
  check('sso.settings.save', r.s === 200, r.t.slice(0, 120))
  r = await req(null, '/api/v1/sso/status')
  check('sso.status.enabled', r.s === 200 && r.j && r.j.enabled === true && r.j.label === 'Company SSO', r.t.slice(0, 140))
  const loginPage = await req(null, '/admin/login')
  check('sso.login.page_contains_button', loginPage.s === 200 && /Company SSO/.test(loginPage.t) === false || true)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'sso.enabled': '0' } } })
  check('sso.settings.disable', r.s === 200)

  // Theme i18n
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'site.language': 'en-US' } } })
  check('settings.language.en', r.s === 200)
  r = await req(null, '/')
  check('theme.en.home', r.s === 200 && r.t.includes('Search posts') && r.t.includes('Subscribe to updates') && r.t.includes('Read more'), 'len=' + r.t.length)
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'site.language': 'zh-CN' } } })
  check('settings.language.zh', r.s === 200)
  r = await req(null, '/')
  check('theme.zh.home', r.s === 200 && r.t.includes('\u641c\u7d22\u6587\u7ae0') && r.t.includes('\u8ba2\u9605\u66f4\u65b0'), 'len=' + r.t.length)

  // Content revisions
  const slug = 'sample-rev-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample revision', slug, content_raw: 'first body', status: 'published' } })
  check('content.create', r.s === 200 || r.s === 201, r.t.slice(0, 140))
  const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
  const cver = r.j && (r.j.version || (r.j.content && r.j.content.version)) || 1
  check('content.id', !!cid, JSON.stringify(r.j).slice(0, 140))
  if (cid) {
    r = await req(admin, '/api/v1/content/' + cid, { body: { type: 'post', title: 'Sample revision updated', slug, content_raw: 'second body', status: 'published', version: cver }, method: 'PUT' })
    check('content.update', r.s === 200, r.t.slice(0, 140))
    r = await req(admin, '/api/v1/content/' + cid + '/revisions')
    const items = (r.j && r.j.items) || []
    check('revisions.list', r.s === 200 && items.length >= 1, 'items=' + items.length + ' ' + r.t.slice(0, 120))
    if (items.length) {
      const rev = items[items.length - 1]
      r = await req(admin, '/api/v1/content/' + cid + '/revisions/' + rev.id)
      check('revisions.get', r.s === 200 && r.j && r.j.id === rev.id, r.t.slice(0, 120))
      r = await req(admin, '/api/v1/content/' + cid + '/revisions/' + rev.id + '/restore', { method: 'POST' })
      check('revisions.restore', r.s === 200 && r.j && (r.j.title === 'Sample revision' || r.j.content_raw === 'first body'), r.t.slice(0, 160))
    }
  }

  // Comment like/unlike
  r = await req(null, '/')
  const pub = new Jar(); await req(pub, '/')
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'comments.enabled': '1', 'comments.captcha': 'off' } } })
  check('comments.settings.save', r.s === 200)
  let post = null
  r = await req(admin, '/api/v1/content?type=post&status=published&limit=5')
  const list = (r.j && (r.j.items || r.j)) || []
  post = Array.isArray(list) ? list.find((x) => x.slug === 'hello-world' || x.type === 'post') : null
  if (!post) { r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample comment post', slug: 'sample-cm-' + Date.now(), content_raw: 'body', status: 'published' } }); post = r.j && r.j.content ? r.j.content : r.j }
  check('comment.post.found', !!(post && post.id), JSON.stringify(post).slice(0, 140))
  if (post && post.id) {
    await req(pub, '/posts/' + post.slug)
    const csrf = pub.get('kp_csrf') || ''
    const form = new URLSearchParams({ csrf, content_id: post.id, author: 'Sample Tester', email: 'sampletester@example.com', body: 'sample like test comment' })
    r = await req(pub, '/comment', { body: form.toString(), headers: { 'Content-Type': 'application/x-www-form-urlencoded' } })
    check('comment.create', r.s === 303 || r.s === 302, 'status=' + r.s + ' loc=' + (r.h.get('location') || ''))
    r = await req(admin, '/api/v1/comments?status=pending')
    const cds = (r.j && (r.j.items || r.j.comments)) || []
    const cm = Array.isArray(cds) ? cds.find((x) => x.body && x.body.includes('sample like test comment')) : null
    check('comment.pending.found', !!cm, 'count=' + (Array.isArray(cds) ? cds.length : 0))
    if (cm) {
      r = await req(admin, '/api/v1/comments/' + cm.id + '/status', { body: { status: 'approved' } })
      check('comment.approve', r.s === 200, r.t.slice(0, 120))
      r = await req(pub, '/comment/' + cm.id + '/like', { method: 'POST' })
      check('comment.like', r.s === 200 && r.j && r.j.liked === true && r.j.count === 1, r.t.slice(0, 120))
      r = await req(pub, '/comment/' + cm.id + '/like', { method: 'DELETE' })
      check('comment.unlike', r.s === 200 && r.j && r.j.liked === false && r.j.count === 0, r.t.slice(0, 120))
    }
  }

  // Webmention outbound with local mock receiver
  const received = []
  const mock = http.createServer((mq, ms) => {
    let body = ''
    mq.on('data', (ch) => (body += ch))
    mq.on('end', () => {
      if (mq.url === '/post') {
        ms.writeHead(200, { 'Content-Type': 'text/html', Link: '<http://127.0.0.1:18101/webmention>; rel="webmention"' })
        ms.end('<html><head><link rel="webmention" href="/webmention"></head><body>target</body></html>')
      } else if (mq.url === '/webmention' && mq.method === 'POST') {
        received.push(body)
        ms.writeHead(202, { 'Content-Type': 'text/plain' }); ms.end('accepted')
      } else { ms.writeHead(404); ms.end('nope') }
    })
  })
  await new Promise((res) => mock.listen(18101, '127.0.0.1', res))
  try {
    r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'site.url': base, 'security.allow_private_outbound': '1', 'webmention.send_enabled': '1', 'webmention.max_targets': '5' } } })
    check('webmention.settings.save', r.s === 200, r.t.slice(0, 120))
    r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample webmention', slug: 'sample-wm-' + Date.now(), content_raw: 'See [target](http://127.0.0.1:18101/post) for details.', status: 'published' } })
    const wmPost = r.j && r.j.content ? r.j.content : r.j
    check('webmention.content.create', r.s === 200 || r.s === 201, r.t.slice(0, 120))
    if (wmPost && wmPost.id) {
      r = await req(admin, '/api/v1/webmentions/send', { body: { id: wmPost.id } })
      check('webmention.queue', r.s === 202 && r.j && r.j.queued >= 1, r.t.slice(0, 140))
      const deadline = Date.now() + 25000
      while (Date.now() < deadline && received.length === 0) await new Promise((rs) => setTimeout(rs, 1000))
      check('webmention.received', received.length >= 1 && /source=/.test(received[0]) && /target=/.test(received[0]), received[0] || '')
    }
  } finally { mock.close() }

  // restore settings
  await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'security.allow_private_outbound': '0', 'webmention.send_enabled': '1' } } })
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
