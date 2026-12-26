// PITR target-time restore verification: snapshot -> marker -> restore -> verify -> rollback.
const base = process.env.KP_BASE || 'http://127.0.0.1:18115'
class Jar {
  constructor() { this.c = new Map() }
  take(r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header() { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get(n) { return this.c.get(n) }
}
async function req(jar, p, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined, redirect: 'manual' })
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
        if (j.version === '1.0.0' && downSeen && (typeof j.uptime !== 'number' || j.uptime <= 4)) return j
      }
    } catch { downSeen = true }
    await sleep(200)
  }
  return null
}
async function main() {
  let admin = await adminJar()
  let r = await req(admin, '/api/v1/ops/pitr/run', { body: {} })
  const snap = (r.j && r.j.file) || ''
  check('pitr.snapshot', r.s === 200 && snap.endsWith('.tar.gz'), r.t.slice(0, 180))
  if (!snap) return
  const markerSlug = 'sample-pitr-marker-' + Date.now()
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'Sample PITR marker ' + markerSlug, slug: markerSlug, content_raw: 'marker body', status: 'published' } })
  const cid = r.j && (r.j.id || (r.j.content && r.j.content.id))
  check('marker.create', (r.s === 200 || r.s === 201) && !!cid, r.t.slice(0, 160))
  if (!cid) return
  const target = new Date(Date.now() + 1000).toISOString()
  r = await req(admin, '/api/v1/ops/pitr/restore', { body: { time: target } })
  const protect = (r.j && r.j.restore && r.j.restore.protect) || r.j && r.j.protect || ''
  check('pitr.restore.request', r.s === 200 && r.j && r.j.ok === true && r.j.selected === snap && !!protect, r.t.slice(0, 300))
  if (!(r.s === 200 && r.j && r.j.ok === true)) return
  const h1 = await waitHealthy()
  check('restart.healthy', !!h1, JSON.stringify(h1))
  if (!h1) return
  admin = await adminJar()
  r = await req(admin, '/api/v1/content/' + cid)
  check('marker.gone_after_pitr_restore', r.s === 404, r.s + ' ' + r.t.slice(0, 120))
  r = await req(admin, '/api/v1/ops/pitr')
  const lr = (r.j && r.j.last_restore) || {}
  check('pitr.restore.recorded', r.s === 200 && lr.file === snap && !!lr.time, JSON.stringify(lr))
  r = await req(admin, '/api/v1/ops/restore/rollback', { body: {} })
  check('rollback.request', r.s === 200 && r.j && r.j.restart === true, r.t.slice(0, 220))
  if (!(r.s === 200 && r.j && r.j.restart === true)) return
  const h2 = await waitHealthy()
  check('rollback.healthy', !!h2, JSON.stringify(h2))
  if (!h2) return
  admin = await adminJar()
  r = await req(admin, '/api/v1/content/' + cid)
  check('marker.back_after_rollback', r.s === 200, r.s + ' ' + r.t.slice(0, 120))
  console.log(process.exitCode ? 'SOME CHECKS FAILED' : 'ALL CHECKS PASSED')
}
main().catch((e) => { console.error('ERROR', e); process.exit(1) })
