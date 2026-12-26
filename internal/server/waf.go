package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/model"
)

var wafPatterns = []string{
	"../", "..\\", "/etc/passwd", "union select", "union+select", "union%20select",
	"information_schema", "sleep(", "benchmark(", "waitfor delay", "drop table",
	"<script", "%3cscript", "javascript:", "onerror=", "onload=", "eval(", "document.cookie",
	"%00", "etc/shadow", "xp_cmdshell",
}

// suspiciousRequest does a cheap signature check over the path and query.
// Request bodies are deliberately not inspected so that editors and importers
// can keep sending HTML/Markdown payloads without false positives.
func suspiciousRequest(r *http.Request) bool {
	raw := strings.ToLower(r.URL.Path + "?" + r.URL.RawQuery)
	decoded := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(raw, "%2e", "."), "%2f", "/"))
	for _, p := range wafPatterns {
		if strings.Contains(raw, p) || strings.Contains(decoded, p) {
			return true
		}
	}
	return false
}

// wafCheckedKey marks requests that already passed the outer WAF gate before
// the full-page cache lookup, so the inner middleware must not charge the
// per-IP budget twice.
const wafCheckedKey ctxKey = 101

// wafMiddleware is the lightweight WAF/CC shield. Enabled by default;
// when security.waf_enabled is off it is a no-op. When enabled it blocks
// common injection signatures, temporarily bans repeat offenders and applies
// a per-IP requests-per-minute budget.
func (s *Server) wafMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.wafCheck(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// wafCheck applies the WAF/CC policy and writes the error response itself when
// a request is rejected. It is also called by pageCacheMiddleware before a
// cached anonymous HTML response is returned (cache hits must not bypass the
// ban list or the per-IP budget).
func (s *Server) wafCheck(w http.ResponseWriter, r *http.Request) bool {
	if r.Context().Value(wafCheckedKey) == true {
		return true
	}
	st := s.Store.Settings(r.Context())
	if st["security.waf_enabled"] != "1" {
		return true
	}
	ip := clientIP(r)
	s.wafMu.Lock()
	if s.wafBans == nil {
		s.wafBans = map[string]time.Time{}
	}
	if until, ok := s.wafBans[ip]; ok {
		if time.Now().Before(until) {
			u := userFrom(r)
			privileged := u != nil && (u.Role == model.RoleSuperAdmin || u.Role == model.RoleAdmin)
			if !privileged {
				s.wafMu.Unlock()
				writeError(w, http.StatusForbidden, "waf_banned", "请求被安全策略暂时拦截，请稍后再试")
				return false
			}
		}
		delete(s.wafBans, ip)
	}
	s.wafMu.Unlock()

	if suspiciousRequest(r) {
		banMin := 10
		if n, err := strconv.Atoi(strings.TrimSpace(st["security.waf_ban_minutes"])); err == nil && n >= 1 && n <= 1440 {
			banMin = n
		}
		s.wafMu.Lock()
		if s.wafBans == nil {
			s.wafBans = map[string]time.Time{}
		}
		s.wafBans[ip] = time.Now().Add(time.Duration(banMin) * time.Minute)
		if len(s.wafBans) > 10000 {
			now := time.Now()
			for k, v := range s.wafBans {
				if now.After(v) {
					delete(s.wafBans, k)
				}
			}
		}
		s.wafMu.Unlock()
		if s.Logger != nil {
			s.Logger.Warn("waf blocked request", "ip", ip, "path", r.URL.Path)
		}
		writeError(w, http.StatusForbidden, "waf_blocked", "请求包含不安全特征，已被拦截")
		return false
	}
	rpm := 240
	if n, err := strconv.Atoi(strings.TrimSpace(st["security.rate_limit_rpm"])); err == nil && n > 0 && n <= 100000 {
		rpm = n
	}
	burst := rpm / 2
	if burst < 10 {
		burst = 10
	}
	u := userFrom(r)
	privileged := u != nil && (u.Role == model.RoleSuperAdmin || u.Role == model.RoleAdmin)
	// Static assets and probes do not consume the per-IP page/API budget;
	// otherwise one page view with many cached media files could throttle a
	// legitimate reader behind a shared NAT/proxy.
	p := r.URL.Path
	staticPath := strings.HasPrefix(p, "/assets/") ||
		strings.HasPrefix(p, "/themes/") ||
		strings.HasPrefix(p, "/media/") ||
		strings.HasPrefix(p, "/uploads/") ||
		p == "/favicon.ico" || p == "/healthz" || p == "/metrics"
	if !privileged && !staticPath && !s.limiter.Allow("waf:"+ip, float64(rpm)/60.0, burst) {
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请稍后再试")
		return false
	}
	return true
}
