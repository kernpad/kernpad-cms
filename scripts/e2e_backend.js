// End-to-end check against a running Kernpad instance with a non-SQLite backend.
// Usage: node scripts/e2e_backend.js http://127.0.0.1:8081 admin Kernpad@2026
const base = process.argv[2]
const user = process.argv[3] || 'admin'
const pass = process.argv[4] || 'Kernpad@2026'

let jar = new Map()

function storeCookies(res) {
  const list = res.headers.getSetCookie ? res.headers.getSetCookie() : []
  for (const raw of list) {
    const [pair] = raw.split(';')
    const idx = pair.indexOf('=')
    if (idx > 0) jar.set(pair.slice(0, idx).trim(), pair.slice(idx + 1).trim())
  }
}

function cookieHeader() {
  return [...jar.entries()].map(([k, v]) => `${k}=${v}`).join('; ')
}

async function req(path, opts = {}) {
  const headers = { ...(opts.headers || {}), cookie: cookieHeader() }
  const res = await fetch(base + path, { ...opts, headers, redirect: 'manual' })
  storeCookies(res)
  return res
}

function csrf() {
  return jar.get('kp_csrf') || ''
}

async function main() {
  const out = {}
  await req('/admin/login')
  let res = await req('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-csrf-token': csrf() },
    body: JSON.stringify({ username: user, password: pass }),
  })
  out.login = res.status

  const title = '中文标题·蓝鲸出没'
  res = await req('/api/v1/content', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-csrf-token': csrf() },
    body: JSON.stringify({
      type: 'post',
      title,
      content_raw: '这是三库测试正文，关键词是蓝鲸与自托管。',
      excerpt: '多库端到端验证',
      status: 'published',
    }),
  })
  out.create = res.status
  const created = await res.json().catch(() => ({}))
  out.slug = created.slug || ''
  out.titleEcho = created.title || ''

  res = await req('/search?q=' + encodeURIComponent('蓝鲸'))
  const html = await res.text()
  out.searchStatus = res.status
  out.searchHit = html.includes('蓝鲸出没')

  if (out.slug) {
    res = await req('/posts/' + encodeURIComponent(out.slug))
    const page = await res.text()
    out.postStatus = res.status
    out.postTitleOk = page.includes('中文标题·蓝鲸出没')
  }

  res = await req('/api/v1/healthz')
  out.health = res.status
  console.log(JSON.stringify(out))
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
