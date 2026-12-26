const fs = require('fs')
const path = require('path')

// parse routes from server.go
const src = fs.readFileSync('internal/server/server.go', 'utf8')
const routes = []
for (const line of src.split('\n')) {
  const m = line.match(/priv(?:\.With\(([^)]*)\))?\.(Get|Post|Put|Delete|Patch)\("([^"]+)",\s*s\.(\w+)/)
  if (m) routes.push({ perm: m[1] || '', method: m[2], path: m[3], fn: m[4] })
}
console.log('routes', routes.length)

// collect handler bodies
const bodies = new Map()
for (const f of fs.readdirSync('internal/server')) {
  if (!f.endsWith('.go') || f.endsWith('_test.go')) continue
  const s = fs.readFileSync(path.join('internal/server', f), 'utf8')
  const re = /func \(s \*Server\) (\w+)\(/g
  let m
  while ((m = re.exec(s))) {
    const start = m.index
    // find next func at column 0 or EOF
    const next = s.indexOf('\nfunc ', start + 5)
    bodies.set(m[1], s.slice(start, next === -1 ? s.length : next))
  }
}

const exempt = new Set(['apiMe', 'apiLogout', 'apiSessionList', 'apiSessionRevoke', 'apiSessionRevokeOthers',
  'apiNotificationList', 'apiNotificationRead', 'apiNotificationReadAll', 'apiDashboard', 'apiAIAssist',
  'apiProfileUpdate', 'apiProfilePassword'])
const suspects = []
for (const r of routes) {
  if (r.perm.includes('RequirePerm')) continue
  const b = bodies.get(r.fn) || ''
  const hasCheck = /auth\.Can\(|auth\.CanEdit|RequirePerm|canApprove|permCheck/.test(b)
  if (!hasCheck && !exempt.has(r.fn)) suspects.push(r)
}
console.log('suspects', suspects.length)
for (const s of suspects) console.log(`${s.method} ${s.path} -> ${s.fn}`)
