const base = process.argv[2]
let jar = new Map()
function storeCookies(res) {
  const list = res.headers.getSetCookie ? res.headers.getSetCookie() : []
  for (const raw of list) {
    const [pair] = raw.split(';')
    const i = pair.indexOf('=')
    if (i > 0) jar.set(pair.slice(0, i).trim(), pair.slice(i + 1).trim())
  }
}
const cookie = () => [...jar].map(([k, v]) => `${k}=${v}`).join('; ')
const csrf = () => jar.get('kp_csrf') || ''
async function req(p, o = {}) {
  const r = await fetch(base + p, { ...o, headers: { ...(o.headers || {}), cookie: cookie() }, redirect: 'manual' })
  storeCookies(r)
  return r
}
;(async () => {
  await req('/admin/login')
  await req('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-csrf-token': csrf() },
    body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }),
  })
  const info = await (await req('/api/v1/ops/db')).json()
  const health = await (await req('/api/v1/ops/health')).json()
  const opt = await req('/api/v1/ops/optimize', { method: 'POST', headers: { 'x-csrf-token': csrf() } })
  const bk = await req('/api/v1/ops/backup', { method: 'POST', headers: { 'x-csrf-token': csrf() } })
  const bkBody = await bk.json().catch(() => ({}))
  console.log(JSON.stringify({
    driver: info.driver, tables: (info.tables || []).length, schema: info.schema_version,
    health: health.status, schema2: health.schema_version,
    optimize: opt.status, backup: bk.status, backupCode: bkBody?.error?.code, backupMsg: bkBody?.error?.message,
  }))
})().catch((e) => { console.error(e); process.exit(1) })
