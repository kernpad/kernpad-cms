// End-to-end check for the v2.10 AI assistant against a local mock OpenAI server.
const http = require('http')

const base = 'http://127.0.0.1:8080'
const jar = new Map()
const save = (r) => {
  for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) {
    const [p] = l.split(';')
    const i = p.indexOf('=')
    if (i > 0) jar.set(p.slice(0, i), p.slice(i + 1))
  }
}
const cookie = () => [...jar].map(([k, v]) => `${k}=${v}`).join('; ')

const mock = http.createServer((req, res) => {
  let body = ''
  req.on('data', (c) => (body += c))
  req.on('end', () => {
    let parsed = {}
    try { parsed = JSON.parse(body) } catch {}
    const user = parsed?.messages?.[1]?.content || ''
    const text = body.includes('候选标题')
      ? '标题一\n标题二\n标题三\n标题四\n标题五'
      : '这是 AI 生成的摘要。'
    res.writeHead(200, { 'Content-Type': 'application/json' })
    res.end(JSON.stringify({ choices: [{ message: { content: text } }] }))
  })
})

async function login() {
  save(await fetch(`${base}/admin/login`))
  save(await fetch(`${base}/api/v1/auth/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': jar.get('kp_csrf') },
    body: JSON.stringify({ username: 'admin', password: 'Kernpad@2026' })
  }))
}

async function putSettings(settings) {
  return fetch(`${base}/api/v1/settings`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json', Cookie: cookie(), 'X-CSRF-Token': jar.get('kp_csrf') },
    body: JSON.stringify({ settings })
  })
}

async function assist(action) {
  const r = await fetch(`${base}/api/v1/ai/assist`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: cookie(), 'X-CSRF-Token': jar.get('kp_csrf') },
    body: JSON.stringify({ action, title: '测试标题', content: '## 正文\n\n这是一段用于测试的内容。' })
  })
  return { status: r.status, body: await r.text() }
}

mock.listen(18081, '127.0.0.1', async () => {
  try {
    await login()
    console.log('enable:', (await putSettings({
      'ai.enabled': '1',
      'ai.base_url': 'http://127.0.0.1:18081/v1',
      'ai.model': 'mock-model',
      'ai.api_key': 'k',
      'ai.max_tokens': '200',
      'ai.temperature': '0.5'
    })).status)

    const summary = await assist('summary')
    console.log('summary:', summary.status, summary.body.slice(0, 120))
    const titles = await assist('titles')
    console.log('titles:', titles.status, titles.body.slice(0, 160))

    await putSettings({ 'ai.base_url': 'http://127.0.0.1:18082/v1' })
    const bad = await assist('summary')
    console.log('unreachable:', bad.status, bad.body.slice(0, 100))

    await putSettings({ 'ai.enabled': '0', 'ai.base_url': '', 'ai.model': '', 'ai.api_key': '' })
    console.log('disabled:', (await assist('summary')).status)
  } finally {
    mock.close()
  }
})
