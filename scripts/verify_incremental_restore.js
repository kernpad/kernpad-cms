// incremental backup + restore verification: create incremental snapshot,
// mutate content, restore snapshot (server restarts), verify marker gone and
// roll back the automatic protection backup to bring the marker back.
const base = process.env.KP_BASE || 'http://127.0.0.1:18106'
class Jar {
  constructor() { this.c = new Map() }
  take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, p, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? (typeof opts.body === 'string' || opts.body instanceof FormData ? opts.body : JSON.stringify(opts.body)) : undefined, redirect: opts.redirect || 'manual' })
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
async function waitHealthy() {
  let downSeen = false
  const deadline = Date.now() + 45000
  while (Date.now() < deadline) {
    try {
      const r = await fetch(base + '/healthz')
      if (r.ok) {
        const j = await r.json()
        if (String(j.version || '').startsWith('15.0.') && downSeen && (typeof j.uptime !== 'number' || j.uptime <= 3)) return j
      }
    } catch { downSeen = true }
    await sleep(200)
  }
  return null
}
async function main() {
  const admin = await adminJar()
  let r = await req(admin, '/api/v1/ops/site-incremental/run', { body: {} })
  const snap = r.j && r.j.snapshot && r.j.snapshot.id
  check('incremental.run', r.s === 200 && /^inc-/.test(snap || ''), r.t.slice(0, 180))
  const slug = 'sample-restore-marker-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample restore marker ' + slug, slug, content_raw: 'marker body', status: 'published' } })
  const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
  check('marker.create', (r.s === 200 || r.s === 201) && !!cid, r.t.slice(0, 160))
  if (!snap || !cid) return
  r = await req(admin, '/api/v1/ops/site-incremental/restore', { body: { snapshot: snap } })
  const protect = (r.j && r.j.protect) || ''
  check('restore.request', r.s === 200 && r.j && r.j.restart === true && !!protect, r.t.slice(0, 300))
  if (!(r.s === 200 && r.j && r.j.restart === true)) return
  const h1 = await waitHealthy()
  check('restart.healthy', !!h1, JSON.stringify(h1))
  if (!h1) return
  let admin2 = await adminJar()
  r = await req(admin2, '/api/v1/content/' + cid)
  check('marker.gone_after_restore', r.s === 404, r.s + ' ' + r.t.slice(0, 100))
  r = await req(admin2, '/api/v1/ops/restore/status')
  const last = (r.j && r.j.last) || {}
  check('restore.status.applied', r.s === 200 && last.protect === protect && last.status === 'applied' && r.j.pending === false, r.t.slice(0, 240))
  r = await req(admin2, '/api/v1/ops/restore/rollback', { body: {} })
  check('rollback.request', r.s === 200 && r.j && r.j.restart === true, r.t.slice(0, 200))
  if (!(r.s === 200 && r.j && r.j.restart === true)) return
  const h2 = await waitHealthy()
  check('rollback.healthy', !!h2, JSON.stringify(h2))
  if (!h2) return
  admin2 = await adminJar()
  r = await req(admin2, '/api/v1/content/' + cid)
  check('marker.back_after_rollback', r.s === 200, r.s + ' ' + r.t.slice(0, 100))
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
