const fs = require('fs')
const base = process.env.KP_BASE || 'http://127.0.0.1:18160'
const ts = Date.now()
class Jar {
  constructor () { this.c = new Map() }
  take (r) { for (const l of (r.headers.getSetCookie ? r.headers.getSetCookie() : [])) { const [p] = l.split(';'); const i = p.indexOf('='); if (i > 0) this.c.set(p.slice(0, i), p.slice(i + 1)) } }
  header () { return [...this.c.entries()].map(([k, v]) => k + '=' + v).join('; ') }
  get (n) { return this.c.get(n) }
}
async function req (jar, p, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  if (jar && jar.header()) headers.Cookie = jar.header()
  if (opts.body !== undefined && !headers['Content-Type'] && !(opts.body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (jar) { const csrf = jar.get('kp_csrf'); if (csrf) headers['X-CSRF-Token'] = csrf }
  let body = opts.body
  if (body instanceof URLSearchParams) body = body.toString()
  else if (body !== undefined && !(body instanceof FormData) && typeof body !== 'string') body = JSON.stringify(body)
  const r = await fetch(base + p, { method: opts.method || (opts.body !== undefined ? 'POST' : 'GET'), headers, body, redirect: opts.redirect || 'manual' })
  if (jar) jar.take(r)
  const text = await r.text(); let json = null; try { json = JSON.parse(text) } catch {}
  return { s: r.status, j: json, t: text, h: r.headers }
}
function check (name, cond, extra = '') { console.log((cond ? 'PASS ' : 'FAIL ') + name + (extra ? ' ' + String(extra).slice(0, 180) : '')); if (!cond) process.exitCode = 1 }
async function main () {
  const admin = new Jar()
  let r = await req(admin, '/install')
  check('install.page', r.s === 200)
  const form = new URLSearchParams({ site_title: 'Kernpad QA 221', username: 'admin', email: 'admin@example.com', password: 'Kernpad@2026', sample: '1' })
  r = await req(admin, '/install', { body: form, headers: { 'Content-Type': 'application/x-www-form-urlencoded' } })
  check('install.submit', r.s === 303 || r.s === 302, r.s + ' ' + (r.h.get('location') || ''))
  await req(admin, '/admin/login')
  r = await req(admin, '/api/v1/auth/login', { body: { username: 'admin', password: 'Kernpad@2026' } })
  check('login', r.s === 200, r.s)

  // workflow visual settings storage
  const steps = JSON.stringify([{ name: '编辑初审', roles: ['editor'], sla_hours: 12 }, { name: '主编终审', approver_ids: [], sla_hours: 24 }])
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'workflow.enabled': '1', 'workflow.steps': steps } } })
  check('workflow.save', r.s === 200, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/settings')
  check('workflow.load', r.s === 200 && r.j && r.j.settings && r.j.settings['workflow.steps'] === steps, r.s)

  // content + preview link TTL + notes
  r = await req(admin, '/api/v1/content', { body: { type: 'post', title: 'V221 测试 ' + ts, content_raw: '正文', status: 'draft' } })
  const c = r.j && (r.j.id ? r.j : (r.j.content || r.j.item))
  const cid = c && c.id
  check('content.create', r.s === 201 && !!cid, r.s)
  r = await req(admin, '/api/v1/content/' + cid + '/preview-link', { body: { days: 12 } })
  check('preview.days', r.s === 200 && r.j.expires_in_days === 12 && String(r.j.url).includes('preview='), r.t.slice(0, 120))
  r = await req(admin, '/api/v1/content/' + cid + '/preview-link', { body: { days: 200 } })
  check('preview.clamp', r.s === 200 && r.j.expires_in_days === 90, r.t.slice(0, 120))
  r = await req(admin, '/api/v1/content/' + cid + '/notes', { body: { body: '请精简开头，@admin 看一下' } })
  check('note.create', r.s === 201 && r.j && r.j.id, r.s)
  const nid = r.j && r.j.id
  r = await req(admin, '/api/v1/content/' + cid + '/notes')
  check('note.list', r.s === 200 && Array.isArray(r.j.items) && r.j.items.some(x => x.id === nid), r.s)
  r = await req(admin, '/api/v1/content/' + cid + '/notes', { body: { body: '' } })
  check('note.reject_empty', r.s === 400, r.s)
  r = await req(admin, '/api/v1/content/notes/' + nid, { method: 'DELETE' })
  check('note.delete', r.s === 200, r.s)
  r = await req(admin, '/api/v1/content/' + cid + '/notes')
  check('note.list_after_delete', r.s === 200 && !(r.j.items || []).some(x => x.id === nid), r.s)

  // AI batch queue + budget
  r = await req(admin, '/api/v1/content/ai-jobs', { body: { ids: [cid], action: 'bogus' } })
  check('ai_job.bad_action', r.s === 400, r.s)
  r = await req(admin, '/api/v1/content/ai-jobs', { body: { ids: [cid], action: 'cover' } })
  check('ai_job.enqueue', r.s === 202 && r.j && r.j.job && r.j.job.id, r.t.slice(0, 140))
  r = await req(admin, '/api/v1/content/ai-jobs')
  check('ai_job.list', r.s === 200 && Array.isArray(r.j.items) && r.j.items.length >= 1 && r.j.budget && typeof r.j.budget.limit === 'number', r.t.slice(0, 160))
  r = await req(admin, '/api/v1/settings', { method: 'PUT', body: { settings: { 'ai.budget_items': '1' } } })
  check('ai_budget.set', r.s === 200, r.s)
  // Wait briefly so the queued cover job leaves pending/running and counts toward monthly usage.
  await new Promise(resolve => setTimeout(resolve, 900))
  r = await req(admin, '/api/v1/content/ai-jobs', { body: { ids: [cid], action: 'cover' } })
  check('ai_budget.enforced', r.s === 429 && r.j && r.j.error && r.j.error.code === 'ai_budget_exceeded', r.s + ' ' + r.t.slice(0, 120))

  // media upload still works
  const png = fs.readFileSync('assets/brand/icon-180.png')
  const fd = new FormData(); fd.append('file', new Blob([png], { type: 'image/png' }), 'qa221-' + ts + '.png')
  r = await req(admin, '/api/v1/media', { body: fd })
  check('media.upload', (r.s === 200 || r.s === 201) && /"id"/.test(r.t), r.s + ' ' + r.t.slice(0, 100))

  // frontend chunks contain the new features
  r = await req(null, '/admin/')
  const jsMatch = r.t.match(/assets\/index-[A-Za-z0-9_-]+\.js/)
  check('admin.spa', r.s === 200 && !!jsMatch, r.s)
  for (const chunk of ['ContentHubView-BCOCAUPH.js', 'ContentEditView-BkturQj5.js', 'SystemHubView-BY58x_tM.js']) {
    r = await req(null, '/admin/assets/' + chunk)
    check('chunk.' + chunk, r.s === 200 && r.t.length > 1000, r.s + ' len=' + r.t.length)
  }
  r = await req(null, '/admin/assets/ContentHubView-BCOCAUPH.js')
  check('chunk.ai_jobs_ui', r.t.includes('ai-jobs') || r.t.includes('AI 批量任务'), 'len=' + r.t.length)
  r = await req(null, '/admin/assets/ContentEditView-BkturQj5.js')
  check('chunk.notes_ui', r.t.includes('协作批注'), 'len=' + r.t.length)
  r = await req(null, '/admin/assets/SystemHubView-BY58x_tM.js')
  check('chunk.workflow_ui', r.t.includes('审核流程') || r.t.includes('workflow.steps'), 'len=' + r.t.length)
}
main().catch(err => { console.error(err); process.exit(1) })
