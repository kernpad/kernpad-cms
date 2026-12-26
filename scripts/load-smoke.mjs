#!/usr/bin/env node
// Zero-dependency concurrent soak/load test for Kernpad public endpoints.
// Usage: node scripts/load-smoke.mjs [--base URL] [--concurrency 10] [--duration 60]
//   [--paths /healthz,/,/admin/login] [--out report.json] [--max-p95 2000] [--max-error-rate 1]
import http from 'node:http'
import https from 'node:https'
import { writeFileSync } from 'node:fs'
import { performance } from 'node:perf_hooks'
import { setTimeout as sleep } from 'node:timers/promises'

const args = process.argv.slice(2)
const argOf = (name, fallback) => { const i = args.indexOf(name); return i >= 0 && args[i + 1] ? args[i + 1] : fallback }
const base = new URL(argOf('--base', process.env.KP_BASE || 'http://127.0.0.1:8080'))
const concurrency = Math.max(1, Number(argOf('--concurrency', process.env.KP_CONCURRENCY || 10)))
const duration = Math.max(1, Number(argOf('--duration', process.env.KP_DURATION || 10))) * 1000
const outFile = argOf('--out', '')
const maxP95 = Number(argOf('--max-p95', process.env.KP_MAX_P95_MS || 2000))
const maxErrRate = Number(argOf('--max-error-rate', process.env.KP_MAX_ERROR_RATE || 1))
const progressSec = Number(argOf('--progress', process.env.KP_PROGRESS_SEC || 5))
const client = base.protocol === 'https:' ? https : http
const paths = argOf('--paths', '/healthz,/,/admin/login').split(',').map(s => s.trim()).filter(Boolean)
const agent = new client.Agent({ keepAlive: true, maxSockets: concurrency * 2 })
function req(path) {
  return new Promise((resolve, reject) => {
    const t0 = performance.now()
    const r = client.request(new URL(path, base), { method: 'GET', agent, timeout: 10000 }, (res) => {
      res.resume()
      res.on('end', () => resolve({ ms: performance.now() - t0, status: res.statusCode }))
    })
    r.on('timeout', () => { r.destroy(new Error('timeout')) })
    r.on('error', reject)
    r.end()
  })
}
const lat = []; let ok = 0, errors = 0, i = 0
const end = Date.now() + duration
const statusCounts = {}
async function worker() {
  while (Date.now() < end) {
    try {
      const res = await req(paths[i++ % paths.length])
      lat.push(res.ms)
      statusCounts[res.status] = (statusCounts[res.status] || 0) + 1
      if (res.status && res.status < 500) ok++; else errors++
    } catch { errors++ }
  }
}
const t0 = performance.now()
const progress = progressSec > 0 ? setInterval(() => {
  const done = ok + errors
  const elapsedSec = Math.max(0.001, (performance.now() - t0) / 1000)
  const sorted = [...lat].sort((a, b) => a - b)
  const p95 = sorted.length ? sorted[Math.min(sorted.length - 1, Math.floor(sorted.length * 0.95))] : 0
  console.log(`[progress] ${elapsedSec.toFixed(1)}s requests=${done} rps=${(done / elapsedSec).toFixed(1)} errors=${errors} p95=${p95.toFixed(1)}ms`)
}, progressSec * 1000) : null
await Promise.all(Array.from({ length: concurrency }, worker))
if (progress) clearInterval(progress)
const elapsed = (performance.now() - t0) / 1000
lat.sort((a, b) => a - b)
const pct = (p) => lat.length ? lat[Math.min(lat.length - 1, Math.floor(lat.length * p))].toFixed(1) : '0'
const total = ok + errors
const report = {
  base: base.href, concurrency, seconds: Number(elapsed.toFixed(2)), requests: total,
  rps: Number((total / elapsed).toFixed(1)), errors, errorRate: total ? Number((errors / total * 100).toFixed(2)) : 100,
  p50_ms: pct(0.5), p95_ms: pct(0.95), p99_ms: pct(0.99), max_ms: lat.length ? lat[lat.length - 1].toFixed(1) : '0',
  status_counts: statusCounts,
}
console.log(JSON.stringify(report, null, 2))
if (outFile) writeFileSync(outFile, JSON.stringify(report, null, 2))
agent.destroy()
process.exit(report.errorRate <= maxErrRate && Number(report.p95_ms) <= maxP95 ? 0 : 1)
