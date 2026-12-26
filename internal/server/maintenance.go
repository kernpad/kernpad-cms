package server

import (
	"context"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"

	"kernpad/internal/model"
)

// maintenanceState caches the maintenance flag so every public request does
// not hit the settings table.
type maintenanceState struct {
	mu      sync.RWMutex
	enabled bool
	message string
	title   string
	loaded  time.Time
}

const maintenanceTTL = 10 * time.Second

func (s *Server) maintenance() (bool, string, string) {
	now := time.Now()
	s.maintenanceState.mu.RLock()
	stale := now.Sub(s.maintenanceState.loaded) > maintenanceTTL
	enabled, msg, title := s.maintenanceState.enabled, s.maintenanceState.message, s.maintenanceState.title
	s.maintenanceState.mu.RUnlock()
	if !stale {
		return enabled, msg, title
	}
	settings := s.Store.Settings(context.Background())
	enabled = settings["site.maintenance"] == "1"
	msg = strings.TrimSpace(settings["site.maintenance_message"])
	if msg == "" {
		msg = "站点正在做一次短暂的整理，稍后回来。"
	}
	title = strings.TrimSpace(settings["site.title"])
	if title == "" {
		title = "Kernpad"
	}
	s.maintenanceState.mu.Lock()
	s.maintenanceState.enabled = enabled
	s.maintenanceState.message = msg
	s.maintenanceState.title = title
	s.maintenanceState.loaded = now
	s.maintenanceState.mu.Unlock()
	return enabled, msg, title
}

func (s *Server) invalidateMaintenance() {
	s.maintenanceState.mu.Lock()
	s.maintenanceState.loaded = time.Time{}
	s.maintenanceState.mu.Unlock()
}

func (s *Server) maintenanceBypass(path string) bool {
	switch {
	case path == "/healthz",
		strings.HasPrefix(path, "/admin"),
		strings.HasPrefix(path, "/assets/"),
		strings.HasPrefix(path, "/themes/"),
		strings.HasPrefix(path, "/media/"),
		strings.HasPrefix(path, "/api/v1/auth/"),
		path == "/favicon.ico",
		path == "/robots.txt",
		path == "/setup":
		return true
	}
	return false
}

// maintenanceGate renders a 503 page for visitors while the operator is
// editing. Signed-in administrators keep full access so they can preview.
func (s *Server) maintenanceGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enabled, msg, title := s.maintenance()
		if !enabled || s.maintenanceBypass(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if u, _ := r.Context().Value(ctxUser).(*model.User); u != nil && (u.Role == "super_admin" || u.Role == "admin") {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusServiceUnavailable, "maintenance", "站点维护中，请稍后重试")
			return
		}
		s.renderMaintenance(w, title, msg)
	})
}

func (s *Server) renderMaintenance(w http.ResponseWriter, siteTitle, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Retry-After", "300")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	initial := "K"
	if rs := []rune(siteTitle); len(rs) > 0 {
		initial = strings.ToUpper(string(rs[0]))
	}
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex">
<title>` + html.EscapeString(siteTitle) + ` · 维护中</title>
<style>
:root{--ink:#1d2033;--muted:#6b7280;--brand:#4f46e5;--bg:#f7f8fc;--line:#e5e7f0}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:
radial-gradient(900px 500px at 15% 0%, #ede9fe 0%, transparent 60%),
radial-gradient(700px 400px at 90% 100%, #e0f2fe 0%, transparent 55%),var(--bg);
font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Hiragino Sans GB","Microsoft YaHei",sans-serif;color:var(--ink)}
.card{max-width:560px;margin:24px;padding:44px 40px;background:#fff;border:1px solid var(--line);border-radius:24px;box-shadow:0 24px 60px rgba(31,35,64,.08)}
.brand{display:flex;align-items:center;gap:10px;font-weight:700;margin-bottom:26px}
.dot{width:34px;height:34px;border-radius:10px;background:linear-gradient(135deg,#4f46e5,#7c6cf5);display:grid;place-items:center;color:#fff;font-size:16px}
h1{font-size:26px;margin:0 0 12px;letter-spacing:-.01em}
p{margin:0;color:var(--muted);line-height:1.8;font-size:15px}
.foot{margin-top:26px;padding-top:16px;border-top:1px solid var(--line);font-size:12px;color:var(--muted)}
</style></head>
<body><main class="card">
<div class="brand"><span class="dot">` + html.EscapeString(initial) + `</span><span>` + html.EscapeString(siteTitle) + `</span></div>
<h1>站点正在维护</h1>
<p>` + html.EscapeString(message) + `</p>
<div class="foot">如果你是这个站点的管理员，请从 /admin 登录后继续。</div>
</main></body></html>`))
}

func (s *Server) afterSettingsSaved() {
	s.invalidateMaintenance()
}
