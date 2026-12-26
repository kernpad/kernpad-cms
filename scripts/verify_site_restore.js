// full-site backup restore verification (requires a local test server started with the exe so it can self-restart).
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
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
async function waitHealthy(prevUptime) {
  for (let i = 0; i < 40; i++) {
    await sleep(1000)
    try {
      const r = await fetch(base + '/healthz')
      if (r.ok) {
        const j = await r.json()
        if (j.version === '13.0.0' && (typeof prevUptime === 'number' ? j.uptime < prevUptime + 2 : true)) return j
      }
    } catch {}
  }
  return null
}
async function main() {
  const admin = await adminJar()
  let r = await fetch(base + '/healthz'); const h0 = await r.json()
  let adminTry = admin
  r = await req(admin, '/api/v1/ops/backup', { body: {} })
  const file = (r.j && r.j.file) || ''
  check('backup.create', r.s === 200 && file.endsWith('.tar.gz'), r.t.slice(0, 180))
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample restore marker', slug: 'sample-restore-marker', content_raw: 'marker body', status: 'published' } })
  const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
  check('marker.create', (r.s === 200 || r.s === 201) && !!cid, r.t.slice(0, 160))
  check('marker.visible', !!cid && (await req(admin, '/api/v1/content/' + cid)).s === 200)
  r = await req(admin, '/api/v1/ops/restore', { body: { file } })
  check('restore.request', r.s === 200 && r.j && r.j.restart === true, r.t.slice(0, 240))
  if (!(r.s === 200 && r.j && r.j.restart === true)) return
  const h1 = await waitHealthy(h0.uptime)
  check('restart.healthy', !!h1, JSON.stringify(h1))
  if (!h1) return
  const admin2 = await adminJar()
  r = await req(admin2, '/api/v1/content/' + cid)
  check('marker.gone_after_restore', r.s === 404, r.s + ' ' + r.t.slice(0, 120))
  r = await req(admin2, '/api/v1/ops/backups')
  const items = (r.j && r.j.items) || []
  check('backup.preserved', r.s === 200 && items.some((x) => x.file === file), r.t.slice(0, 160))
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
