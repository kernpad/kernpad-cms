#!/usr/bin/env node
// Dependency-free accessibility audit using Chromium DevTools Protocol.
// Usage: node scripts/a11y-audit.mjs [--base http://127.0.0.1:8080] [--out report.json]
// Checks: lang, title, h1, landmarks, skip link, button/link names, image alt,
// visible form control labels, duplicate ids, and basic text contrast sampling.
import { spawn } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'

const args = process.argv.slice(2)
const argOf = (name, fallback) => { const i = args.indexOf(name); return i >= 0 && args[i + 1] ? args[i + 1] : fallback }
const base = (argOf('--base', process.env.KP_BASE || 'http://127.0.0.1:8080')).replace(/\/$/, '')
const outFile = argOf('--out', '')
const user = process.env.KP_E2E_USER || 'admin'
const pass = process.env.KP_E2E_PASS || 'Kernpad@2026'
const cdpPort = Number(process.env.KP_CDP_PORT || 9362)
const browser = process.env.KP_BROWSER || [
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  '/usr/bin/chromium', '/usr/bin/chromium-browser', '/usr/bin/google-chrome',
  '/usr/bin/microsoft-edge', '/snap/bin/chromium',
].find(p => existsSync(p))
if (!browser) { console.error('No Chromium/Edge browser found; set KP_BROWSER'); process.exit(2) }
const profile = mkdtempSync(join(tmpdir(), 'kernpad-a11y-'))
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
  let id = 0; const pending = new Map()
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data)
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
  const AUDIT = `(() => {
    const out = { violations: [] };
    const add = (rule, el, detail) => out.violations.push({ rule, detail, html: (el?.outerHTML || '').replace(/\\s+/g, ' ').slice(0, 160) });
    if (!document.documentElement.lang) add('html-lang', document.documentElement, 'html lang is missing');
    if (!document.title.trim()) add('document-title', document.documentElement, 'empty title');
    const h1s = [...document.querySelectorAll('h1')].filter(e => e.offsetParent !== null);
    if (h1s.length === 0) add('h1-missing', document.body, 'no visible h1');
    if (!document.querySelector('main')) add('landmark-main', document.body, 'no main landmark');
    const nameOf = (el) => (el.getAttribute('aria-label') || el.getAttribute('title') || el.innerText || el.getAttribute('alt') || '').trim();
    for (const el of document.querySelectorAll('button, [role="button"], a[href]')) {
      if (el.offsetParent === null) continue;
      if (!nameOf(el) && !el.querySelector('[aria-label], img[alt]')) add('control-name', el, 'interactive control without accessible name');
    }
    for (const img of document.querySelectorAll('img')) {
      if (img.offsetParent === null) continue;
      if (!img.hasAttribute('alt')) add('img-alt', img, 'img missing alt attribute');
    }
    const labelFor = (el) => {
      if (el.getAttribute('aria-label') || el.getAttribute('aria-labelledby') || el.getAttribute('title')) return true;
      if (el.closest('label')) return true;
      if (el.id && document.querySelector('label[for="' + CSS.escape(el.id) + '"]')) return true;
      const wrap = el.closest('.el-form-item');
      return !!(wrap && wrap.querySelector('.el-form-item__label'));
    };
    for (const el of document.querySelectorAll('input, select, textarea')) {
      if (el.type === 'hidden' || el.offsetParent === null) continue;
      if (el.type === 'checkbox' || el.type === 'radio') {
        if (!labelFor(el)) add('form-label', el, 'checkbox/radio without label');
        continue;
      }
      if (!labelFor(el)) add('form-label', el, 'form control without accessible label');
    }
    const ids = new Map();
    for (const el of document.querySelectorAll('[id]')) ids.set(el.id, (ids.get(el.id) || 0) + 1);
    for (const [id, count] of ids) if (count > 1) out.violations.push({ rule: 'duplicate-id', detail: id + ' x' + count });
    if (document.querySelector('.admin-shell') && !document.querySelector('.kp-skip-link')) add('skip-link', document.body, 'admin shell has no skip link');
    // Contrast sampling for visible text elements (supports gradients, alpha compositing and gradient text).
    const parseAll = (c) => {
      const res = [];
      const re = /rgba?\\(([^)]+)\\)|#([0-9a-fA-F]{3,8})\\b/g;
      let m;
      while ((m = re.exec(c || ''))) {
        if (m[1]) {
          const p = m[1].split(',').map(Number);
          if (p.length >= 3) res.push({ r: p[0], g: p[1], b: p[2], a: p.length > 3 ? p[3] : 1 });
        } else {
          let h = m[2];
          if (h.length === 3 || h.length === 4) h = [...h].map(x => x + x).join('');
          if (h.length === 6 || h.length === 8) {
            res.push({ r: parseInt(h.slice(0, 2), 16), g: parseInt(h.slice(2, 4), 16), b: parseInt(h.slice(4, 6), 16), a: h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1 });
          }
        }
      }
      return res;
    };
    const parse = (c) => parseAll(c)[0] || null;
    const lum = (c) => { const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4) }; return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b); };
    const ratio = (a, b) => { const l1 = lum(a), l2 = lum(b); return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05); };
    const blend = (top, base) => {
      const a = top.a + base.a * (1 - top.a);
      if (a <= 0.001) return { r: 255, g: 255, b: 255, a: 1 };
      return { r: Math.round((top.r * top.a + base.r * base.a * (1 - top.a)) / a), g: Math.round((top.g * top.a + base.g * base.a * (1 - top.a)) / a), b: Math.round((top.b * top.a + base.b * base.a * (1 - top.a)) / a), a };
    };
    const bgCandidates = (el) => {
      const chain = [];
      for (let n = el; n; n = n.parentElement) chain.push(n);
      let bases = [{ r: 255, g: 255, b: 255, a: 1 }];
      let unknownImage = false;
      for (const n of chain.reverse()) {
        const cs = getComputedStyle(n);
        const bg = parse(cs.backgroundColor);
        const img = cs.backgroundImage || 'none';
        const stops = img !== 'none' ? parseAll(img) : [];
        if (img !== 'none' && img.includes('url(') && stops.length === 0) unknownImage = true;
        if (stops.length) {
          const next = [];
          for (const base of bases) {
            for (const stop of stops) next.push(blend({ r: stop.r, g: stop.g, b: stop.b, a: stop.a }, base));
            if (bg && bg.a > 0.02) next.push(blend(bg, base));
          }
          bases = next;
        } else if (bg && bg.a > 0.02) {
          bases = bases.map((b) => blend(bg, b));
          if (bg.a >= 0.99) unknownImage = false;
        }
      }
      return { bases, unknownImage };
    };
    let contrastChecked = 0, contrastFailures = 0;
    for (const el of document.querySelectorAll('p, span, a, button, label, h1, h2, h3, li, td, th, small, strong, em')) {
      if (el.offsetParent === null || !el.childNodes.length) continue;
      const txt = [...el.childNodes].filter(n => n.nodeType === 3).map(n => n.textContent.trim()).join('');
      if (!txt) continue;
      const cs = getComputedStyle(el);
      let fgs = parseAll(cs.color);
      const clip = (cs.webkitBackgroundClip || cs.backgroundClip || '').toString();
      const gradText = clip.includes('text') && cs.backgroundImage && cs.backgroundImage !== 'none';
      if ((!fgs.length || fgs[0].a < 0.5) && gradText) {
        fgs = parseAll(cs.backgroundImage).map((c) => ({ r: c.r, g: c.g, b: c.b, a: 1 }));
      }
      if (!fgs.length) continue;
      const { bases, unknownImage } = bgCandidates(gradText ? (el.parentElement || el) : el);
      if (!bases.length || unknownImage) continue;
      const size = parseFloat(cs.fontSize) || 14; const weight = parseInt(cs.fontWeight, 10) || 400;
      const need = size >= 24 || (size >= 18.66 && weight >= 700) ? 3 : 4.5;
      let worst = Infinity;
      let worstFg = fgs[0];
      for (const fg0 of fgs) {
        for (const bg of bases) {
          const fg = fg0.a >= 0.99 ? fg0 : blend(fg0, bg);
          const r = ratio(fg, bg);
          if (r < worst) { worst = r; worstFg = fg0; }
        }
      }
      contrastChecked++;
      if (worst + 0.02 < need) { contrastFailures++; if (out.violations.filter(v => v.rule === 'contrast').length < 12) out.violations.push({ rule: 'contrast', detail: worst.toFixed(2) + ' < ' + need + ' "' + txt.slice(0, 30) + '"', html: (el.outerHTML || '').replace(/\\s+/g, ' ').slice(0, 120) }); }
    }
    out.contrast = { checked: contrastChecked, failures: contrastFailures };
    return out;
  })()`
  await send('Page.enable'); await send('Runtime.enable')
  await send('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false })
  const report = []
  const audit = async (route, label) => {
    await send('Page.navigate', { url: `${base}${route}` }); await sleep(1800)
    const r = await evalJ(AUDIT); report.push({ label, route, ...r })
    console.log(`${r.violations.length === 0 ? 'PASS' : 'WARN'} ${label} violations=${r.violations.length} contrast=${r.contrast.failures}/${r.contrast.checked}`)
    for (const v of r.violations.slice(0, 6)) console.log(`   - ${v.rule}: ${v.detail}`)
  }
  await audit('/admin/login', 'admin-login')
  await evalJ(`(async()=>{const set=(el,v)=>{Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(el,v);el.dispatchEvent(new Event('input',{bubbles:true}))};const u=document.querySelector('input[type="text"],input[name="username"],input[autocomplete="username"]');const p=document.querySelector('input[type="password"]');if(u){set(u,${JSON.stringify(user)});set(p,${JSON.stringify(pass)});const b=document.querySelector('form button[type="submit"]')||[...document.querySelectorAll('button')].find(x=>/登录|Sign in|Login/i.test(x.innerText));b&&b.click();}await new Promise(r=>setTimeout(r,1600));return location.href})()`)
  await audit('/', 'front-home')
  await audit('/admin/', 'admin-workbench')
  await audit('/admin/content', 'admin-content')
  await audit('/admin/system?section=ops', 'admin-ops')
  if (outFile) writeFileSync(outFile, JSON.stringify(report, null, 2))
  const adminViolations = report.reduce((n, p) => n + p.violations.filter(v => v.rule !== 'contrast').length, 0)
  const contrastFailures = report.reduce((n, p) => n + p.contrast.failures, 0)
  console.log(`SUMMARY structural=${adminViolations} contrastWarnings=${contrastFailures}`)
  exitCode = adminViolations === 0 ? 0 : 1
} catch (e) {
  console.error('accessibility audit failed:', e.message)
} finally {
  try { proc.kill() } catch {}
  await sleep(300)
  try { rmSync(profile, { recursive: true, force: true }) } catch {}
}
process.exit(exitCode)
