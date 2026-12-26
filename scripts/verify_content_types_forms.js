const base = 'http://127.0.0.1:8080'
const cookies = new Map()
function keep(r) {
  const raw = r.headers.getSetCookie ? r.headers.getSetCookie() : []
  for (const l of raw) {
    const [p] = l.split(';')
    const i = p.indexOf('=')
    if (i > 0) cookies.set(p.slice(0, i), p.slice(i + 1))
  }
}
const ck = () => [...cookies].map(([k, v]) => k + '=' + v).join('; ')
const csrf = () => cookies.get('kp_csrf') || ''
async function api(path, opts = {}) {
  const headers = { Cookie: ck(), ...(opts.headers || {}) }
  if (opts.body) headers['Content-Type'] = 'application/json'
  if (opts.method && opts.method !== 'GET') headers['X-CSRF-Token'] = csrf()
  const r = await fetch(base + path, { ...opts, headers })
  keep(r)
  const text = await r.text()
  let json = null
  try { json = JSON.parse(text) } catch {}
  return { status: r.status, json, text }
}
;(async () => {
  let r = await fetch(base + '/admin/login')
  keep(r)
  r = await api('/api/v1/auth/login', { method: 'POST', body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' }) })
  console.log('login', r.status)

  r = await api('/api/v1/content-types', { method: 'POST', body: JSON.stringify({ slug: 'sampleProject', name: 'Sample 项目', fields: [{ key: 'client', label: '客户', type: 'text' }, { key: 'year', label: '年份', type: 'number' }] }) })
  console.log('content-type', r.status, (r.text || '').slice(0, 120))

  const slug = 'sample-custom-fields-' + Date.now().toString().slice(-4)
  r = await api('/api/v1/content', { method: 'POST', body: JSON.stringify({ type: 'post', title: 'Sample 自定义字段演示', slug, content_raw: '这是一篇带自定义字段的文章。', status: 'published', custom_type: 'sampleProject', custom_fields: { client: 'ACME', year: 2026 } }) })
  console.log('create post', r.status, (r.text || '').slice(0, 120))
  let page = await fetch(base + '/posts/' + slug)
  let html = await page.text()
  console.log('post page', page.status, 'field-label', html.includes('客户'), 'field-value', html.includes('ACME'), 'webmention-section', html.includes('来自网络的提及'))

  // form
  const fslug = 'sampleForm'
  r = await api('/api/v1/forms', { method: 'POST', body: JSON.stringify({ slug: fslug, name: 'Sample 联系表单', fields: [{ key: 'name', label: '姓名', type: 'text', required: true }, { key: 'message', label: '留言', type: 'textarea', required: true }], success_text: '已收到，感谢！', enabled: true }) })
  console.log('form save', r.status, (r.text || '').slice(0, 100))
  const formsIndex = await fetch(base + '/forms')
  const fi = await formsIndex.text()
  console.log('forms index', formsIndex.status, 'has-link', fi.includes('/forms/' + fslug))
  const formPage = await fetch(base + '/forms/' + fslug)
  const fp = await formPage.text()
  const qMatch = fp.match(/<strong>(\d+) ([+\-−*])\s*(\d+) = \?<\/strong>/)
  const idMatch = fp.match(/id="kp-cap-id" value="([^"]+)"/)
  console.log('form page', formPage.status, 'has-captcha', !!qMatch, !!idMatch)
  r = await api('/api/v1/forms/' + fslug + '/submit', { method: 'POST', body: JSON.stringify({ name: '张三', message: '你好' }) })
  console.log('submit no captcha', r.status)
  if (qMatch && idMatch) {
    const a = Number(qMatch[1]), op = qMatch[2], b = Number(qMatch[3])
    const ans = op === '+' ? a + b : (op === '-' || op === '−') ? a - b : a * b
    r = await api('/api/v1/forms/' + fslug + '/submit', { method: 'POST', body: JSON.stringify({ name: '张三', message: '你好', captcha_id: idMatch[1], captcha_answer: String(ans) }) })
    console.log('submit with captcha', r.status, (r.text || '').slice(0, 100))
  }

  // newsletter subscribe
  r = await api('/api/v1/newsletter/subscribe', { method: 'POST', body: JSON.stringify({ email: 'samplereader@example.com' }) })
  console.log('newsletter subscribe', r.status, (r.text || '').slice(0, 100))
  const home = await (await fetch(base + '/')).text()
  console.log('footer newsletter', home.includes('kp-newsletter'), 'reader link', home.includes('/reader/login'), 'forms link', home.includes('/forms'))

  // static export
  r = await api('/api/v1/ops/static-export', { method: 'POST', body: '{}' })
  console.log('export', r.status, (r.text || '').slice(0, 140))

  // scheduler jobs kinds
  const jobs = await api('/api/v1/ops/jobs')
  console.log('jobs', jobs.status)
  // openapi
  const spec = await api('/api/v1/openapi.json')
  console.log('openapi', spec.status, spec.json ? Object.keys(spec.json.paths || {}).length : 0)
})()
