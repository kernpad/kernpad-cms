// Meilisearch integration verification using an in-process mock Meilisearch.
const http = require('http')
const base = process.env.KP_BASE || 'http://127.0.0.1:18100'
const KEY = 'sample-meili-key'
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
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
async function adminJar() {
  const jar = new Jar(); await req(jar, '/admin/login')
  const r = await req(jar, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  if (r.s !== 200) throw new Error('admin login failed ' + r.s + ' ' + r.t.slice(0, 160))
  return jar
}
async function startMock() {
  const docs = new Map()
  const server = http.createServer((rq, rs) => {
    let body = ''
    rq.on('data', (c) => (body += c))
    rq.on('end', () => {
      const send = (code, obj) => { rs.writeHead(code, { 'Content-Type': 'application/json' }); rs.end(JSON.stringify(obj)) }
      if (rq.headers.authorization && rq.headers.authorization !== 'Bearer ' + KEY) return send(401, { message: 'bad key' })
      const u = rq.url.split('?')[0]
      let j = {}
      try { j = body ? JSON.parse(body) : {} } catch {}
      if (u === '/health') return send(200, { status: 'available' })
      let m = u.match(/^\/indexes\/([^/]+)(\/.*)?$/)
      if (!m) return send(404, { message: 'not found' })
      const rest = m[2] || ''
      if (rest === '' && rq.method === 'PUT') return send(202, { taskUid: 1 })
      if (rest === '/settings' && rq.method === 'PATCH') return send(202, { taskUid: 2 })
      if (rest === '/stats' && rq.method === 'GET') return send(200, { numberOfDocuments: docs.size })
      if (rest === '/documents' && rq.method === 'POST') { for (const d of j) docs.set(String(d.id), d); return send(202, { taskUid: 3 }) }
      if (rest === '/documents' && rq.method === 'GET') return send(200, { results: [...docs.keys()].map((id) => ({ id })) })
      if (rest === '/documents/delete-batch' && rq.method === 'POST') { for (const id of (j.ids || [])) docs.delete(String(id)); return send(202, { taskUid: 4 }) }
      m = rest.match(/^\/documents\/(.+)$/)
      if (m) {
        const id = decodeURIComponent(m[1])
        if (rq.method === 'PUT') { docs.set(id, j); return send(202, { taskUid: 5 }) }
        if (rq.method === 'DELETE') { docs.delete(id); return send(202, { taskUid: 6 }) }
      }
      if (rest === '/search' && rq.method === 'POST') {
        const q = String(j.q || '').toLowerCase()
        const hits = [...docs.values()].filter((d) => !q || String(d.title || '').toLowerCase().includes(q) || String(d.content || '').toLowerCase().includes(q)).map((d) => ({ id: d.id }))
        return send(200, { hits: hits.slice(0, j.limit || 20) })
      }
      return send(404, { message: 'unknown' })
    })
  })
  await new Promise((res) => server.listen(0, '127.0.0.1', res))
  return { server, docs, port: server.address().port }
}
async function waitFor(fn, ms = 3000) {
  const end = Date.now() + ms
  while (Date.now() < end) { if (await fn()) return true; await sleep(100) }
  return false
}
async function main() {
  const { server, docs, port } = await startMock()
  try {
    const admin = await adminJar()
    let r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'search.meili_host': 'http://127.0.0.1:' + port, 'search.meili_key': KEY, 'search.meili_index': 'kernpad_v13test', 'search.meili_auto': '1' } } })
    check('settings.meili.save', r.s === 200, r.t.slice(0, 120))
    r = await req(admin, '/api/v1/search/meili/status')
    check('meili.status', r.s === 200 && r.j && r.j.configured === true && r.j.ok === true && r.j.index === 'kernpad_v13test', r.t.slice(0, 180))
    r = await req(admin, '/api/v1/search/meili/test', { body: {} })
    check('meili.test', r.s === 200 && r.j && r.j.ok === true, r.t.slice(0, 140))
    const slug = 'sample-meili-' + Date.now()
    r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample Meili Alpha', slug, content_raw: 'meili sync body', status: 'published' } })
    const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
    let cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || 1
    check('content.create', (r.s === 200 || r.s === 201) && !!cid, r.t.slice(0, 140))
    check('meili.sync.create', await waitFor(() => docs.get(cid) && docs.get(cid).title === 'Sample Meili Alpha'))
    r = await req(admin, '/api/v1/content/' + cid, { method: 'PUT', body: { type: 'post', title: 'Sample Meili Beta', slug, content_raw: 'meili sync body 2', status: 'published', version: cver } })
    cver = (r.j && (r.j.version || (r.j.content && r.j.content.version))) || (cver + 1)
    check('content.update', r.s === 200, r.t.slice(0, 140))
    check('meili.sync.update', await waitFor(() => docs.get(cid) && docs.get(cid).title === 'Sample Meili Beta'))
    r = await req(null, '/search?q=Sample%20Meili%20Beta')
    check('front.search.meili', r.s === 200 && r.t.includes('Sample Meili Beta'), r.t.slice(0, 100))
    r = await req(admin, '/api/v1/search/meili/reindex', { body: {} })
    check('meili.reindex', r.s === 200 && r.j && r.j.ok === true && r.j.indexed >= 1, r.t.slice(0, 160))
    r = await req(admin, '/api/v1/content/' + cid + '?purge=1', { method: 'DELETE' })
    check('content.purge', r.s === 200, r.t.slice(0, 140))
    check('meili.sync.delete', await waitFor(() => !docs.has(cid)))
    await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'search.meili_host': '', 'search.meili_key': '', 'search.meili_index': 'kernpad', 'search.meili_auto': '1' } } })
    console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
  } finally {
    server.close()
  }
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
