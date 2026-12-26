#!/usr/bin/env node
// Zero-dependency headless browser E2E smoke for the Kernpad admin SPA.
// Usage: node scripts/e2e-admin.mjs [--base http://127.0.0.1:8080]
// Env: KP_E2E_USER / KP_E2E_PASS (default admin / Kernpad@2026), KP_BROWSER
import { spawn } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'

const args = process.argv.slice(2)
const argOf = (name, fallback) => { const i = args.indexOf(name); return i >= 0 && args[i + 1] ? args[i + 1] : fallback }
const base = (argOf('--base', process.env.KP_BASE || 'http://127.0.0.1:8080')).replace(/\/$/, '')
const user = process.env.KP_E2E_USER || 'admin'
const pass = process.env.KP_E2E_PASS || 'Kernpad@2026'
const cdpPort = Number(process.env.KP_CDP_PORT || 9361)
const browser = process.env.KP_BROWSER || [
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  '/usr/bin/chromium', '/usr/bin/chromium-browser', '/usr/bin/google-chrome',
  '/usr/bin/microsoft-edge', '/snap/bin/chromium',
].find(p => existsSync(p))
if (!browser) { console.error('No Chromium/Edge browser found; set KP_BROWSER'); process.exit(2) }
const profile = mkdtempSync(join(tmpdir(), 'kernpad-e2e-'))
const proc = spawn(browser, ['--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
  `--remote-debugging-port=${cdpPort}`, `--user-data-dir=${profile}`, '--window-size=1440,1000', 'about:blank'], { stdio: 'ignore' })
let exitCode = 1
try {
  let version = null
  for (let i = 0; i < 80; i++) {
    try { const r = await fetch(`http://127.0.0.1:${cdpPort}/json/version`); if (r.ok) { version = await r.json(); break } } catch {}
    await sleep(250)
  }
  if (!version) throw new Error('browser CDP did not start')
  const targets = await (await fetch(`http://127.0.0.1:${cdpPort}/json/list`)).json()
  const ws = new WebSocket(targets.find(t => t.type === 'page').webSocketDebuggerUrl)
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej })
  let id = 0; const pending = new Map(); const jsErrors = []; const badResponses = []
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data)
    if (msg.method === 'Runtime.exceptionThrown') jsErrors.push(msg.params?.exceptionDetails?.exception?.description || 'exception')
    if (msg.method === 'Network.responseReceived') {
      const r = msg.params.response
      if (r.status >= 500) badResponses.push(`${r.status} ${r.url}`)
    }
    if (msg.id && pending.has(msg.id)) {
      const p = pending.get(msg.id); pending.delete(msg.id)
      msg.error ? p.reject(new Error(msg.error.message)) : p.resolve(msg.result)
    }
  }
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const n = ++id; pending.set(n, { resolve, reject }); ws.send(JSON.stringify({ id: n, method, params }))
  })
  const evalJ = async (expression) => {
    const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })
    if (r.exceptionDetails) throw new Error(JSON.stringify(r.exceptionDetails))
    return r.result?.value
  }
  const wait = async (expr, timeout = 12000) => {
    const t0 = Date.now()
    while (Date.now() - t0 < timeout) { if (await evalJ(expr)) return true; await sleep(200) }
    return false
  }
  const results = []
  const check = (name, ok, detail) => { results.push({ name, ok: !!ok }); console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail === undefined ? '' : '  ' + JSON.stringify(detail).slice(0, 240)}`) }
  await send('Page.enable'); await send('Runtime.enable'); await send('Network.enable')
  await send('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false })
  await send('Page.navigate', { url: `${base}/admin/login` }); await sleep(1500)
  await evalJ(`(async()=>{const set=(el,v)=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(el,v);el.dispatchEvent(new Event('input',{bubbles:true}))};const u=document.querySelector('input[type="text"],input[name="username"],input[autocomplete="username"]');const p=document.querySelector('input[type="password"]');if(u){set(u,${JSON.stringify(user)});set(p,${JSON.stringify(pass)});const b=document.querySelector('form button[type="submit"]')||[...document.querySelectorAll('button')].find(x=>/登录|Sign in|Login/i.test(x.innerText));b&&b.click();}await new Promise(r=>setTimeout(r,1600));return location.href})()`)
  const loggedIn = await evalJ(`location.pathname.startsWith('/admin') && location.pathname !== '/admin/login'`)
  check('admin login', loggedIn)
  if (loggedIn) {
    const routes = [
      ['/admin/', '工作台'], ['/admin/content', '内容中心'], ['/admin/community', '社区中心'],
      ['/admin/ecosystem', '生态中心'], ['/admin/system', '系统中心'],
    ]
    for (const [route, marker] of routes) {
      await send('Page.navigate', { url: `${base}${route}` }); await sleep(1500)
      const ok = await wait(`document.querySelector('.hub-page') && document.body.innerText.includes(${JSON.stringify(marker)})`)
      check(`route ${route}`, ok)
    }
    await send('Page.navigate', { url: `${base}/admin/content` }); await sleep(1500)
    const searchOK = await evalJ(`!!document.querySelector('.content-toolbar input, .content-filters input, input[placeholder*="搜索"]')`)
    check('content center controls', searchOK)
    await send('Page.navigate', { url: `${base}/admin/system?section=ops&tab=backups` }); await sleep(1800)
    const opsText = await evalJ(`document.body.innerText`)
    check('PITR second-level UI visible', /PITR 时间点快照/.test(opsText) && /秒级/.test(opsText))
  }
  check('no JavaScript exceptions', jsErrors.length === 0, jsErrors.slice(0, 3))
  check('no HTTP 5xx responses', badResponses.length === 0, badResponses.slice(0, 3))
  exitCode = results.every(r => r.ok) ? 0 : 1
} catch (e) {
  console.error('E2E failed:', e.message)
} finally {
  try { proc.kill() } catch {}
  await sleep(300)
  try { rmSync(profile, { recursive: true, force: true }) } catch {}
}
process.exit(exitCode)
