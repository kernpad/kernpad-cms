const base = 'http://127.0.0.1:8080'
const c = new Map()
const ih = (r) => { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) c.set(p.slice(0, i), p.slice(i + 1)) } }
const ck = () => [...c].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => c.get('kp_csrf')
const jpost = (p, body, extra) => fetch(base + p, { method: 'POST', headers: Object.assign({ 'Content-Type': 'application/json', Cookie: ck(), 'X-CSRF-Token': csrf() }, extra || {}), body: JSON.stringify(body || {}) })

async function adminLogin() {
  await fetch(base + '/admin/login').then(ih)
  const r = await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) })
  ih(r); return r.status
}

;(async () => {
  console.log('login', await adminLogin())

  let r = await fetch(base + '/api/v1/ops/audit/anchor', { headers: { Cookie: ck() } })
  console.log('anchor before', r.status, (await r.text()).slice(0, 160))

  r = await jpost('/api/v1/ops/audit/anchor', { note: 'v56-test' })
  console.log('anchor post', r.status, (await r.text()).slice(0, 200))

  r = await fetch(base + '/api/v1/ops/audit/anchor', { headers: { Cookie: ck() } })
  console.log('anchor after', r.status, (await r.text()).slice(0, 240))

  r = await fetch(base + '/api/v1/ops/audit/verify', { headers: { Cookie: ck() } })
  console.log('verify', r.status, (await r.text()).slice(0, 260))

  // backup triggers anchor refresh
  r = await jpost('/api/v1/ops/backup', {})
  const bk = await r.json()
  console.log('backup', r.status, bk.file)
  r = await fetch(base + '/api/v1/ops/audit/anchor', { headers: { Cookie: ck() } })
  const aj = await r.json()
  console.log('anchor note', aj.state, aj.anchor && aj.anchor.note)

  // 5 failed logins for a fresh username
  c.clear()
  await fetch(base + '/admin/login').then(ih)
  const uname = 'fail' + Date.now().toString().slice(-6)
  for (let i = 1; i <= 5; i++) {
    const fr = await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() }, body: JSON.stringify({ username: uname, password: 'wrong-password' }) })
    if (i === 5) console.log('5th fail status', fr.status)
  }
  console.log('login', await adminLogin())
  r = await fetch(base + '/api/v1/ops/audit?q=security.login_failed&size=5', { headers: { Cookie: ck() } })
  const lj = await r.json()
  console.log('login_failed audit count', (lj.items || []).length, (lj.items || [])[0] && (lj.items[0].action + ' ' + lj.items[0].detail))

  // new-IP alert via trusted proxy header if enabled
  const st = await (await fetch(base + '/api/v1/settings', { headers: { Cookie: ck() } })).json()
  console.log('trusted proxies:', JSON.stringify(st.settings && st.settings['security.trusted_proxies']))
  r = await jpost('/api/v1/settings', { settings: { 'security.trusted_proxies': '127.0.0.1/32,::1/128' } })
  console.log('set trusted', r.status)
  const r1 = await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf(), 'X-Forwarded-For': '203.0.113.9' }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) })
  console.log('new-ip login', r1.status)
  await r1.text()
  const r2 = await fetch(base + '/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf(), 'X-Forwarded-For': '203.0.113.9' }, body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) })
  console.log('same-ip login', r2.status)
  await r2.text()
  r = await fetch(base + '/api/v1/ops/audit?q=login_new_ip&size=5', { headers: { Cookie: ck() } })
  const nj = await r.json()
  console.log('login_new_ip audit', (nj.items || []).length, (nj.items || [])[0] && nj.items[0].detail)
  await jpost('/api/v1/settings', { settings: { 'security.trusted_proxies': st.settings && st.settings['security.trusted_proxies'] || '' } })
})()
