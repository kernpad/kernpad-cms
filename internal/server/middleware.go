package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"

	"kernpad/internal/metrics"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

type ctxKey int

const (
	ctxSession ctxKey = iota
	ctxUser
	ctxAPIToken
	ctxRequestID
	ctxNonce
)

// RequestID assigns a short random id to every request for logs and errors.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 64 {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxRequestID, id)))
	})
}

func requestID(r *http.Request) string {
	id, _ := r.Context().Value(ctxRequestID).(string)
	return id
}

// SecurityHeaders applies the response hardening required by the spec.
func (s *Server) SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if strings.HasPrefix(s.Cfg.BaseURL, "https://") || r.TLS != nil || strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		nonceBytes := make([]byte, 16)
		_, _ = rand.Read(nonceBytes)
		nonce := hex.EncodeToString(nonceBytes)
		ctx := context.WithValue(r.Context(), ctxNonce, nonce)
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			imgSrc := "'self' data: blob:"
			connectSrc := "'self'"
			mediaSrc := "'self'"
			for _, origin := range s.storageOrigins(r.Context()) {
				imgSrc += " " + origin
				connectSrc += " " + origin
				mediaSrc += " " + origin
			}
			csp := "default-src 'self'; " +
				"img-src " + imgSrc + "; " +
				"media-src " + mediaSrc + "; " +
				"style-src 'self' 'unsafe-inline'; " +
				"script-src 'self' 'nonce-" + nonce + "'; " +
				"connect-src " + connectSrc + "; " +
				"font-src 'self' data:; " +
				"frame-ancestors 'self'; base-uri 'self'; form-action 'self'; " +
				"report-uri /api/v1/csp-report"
			h.Set("Content-Security-Policy", csp)
		}
		if strings.HasPrefix(r.URL.Path, "/admin") {
			h.Set("X-Robots-Tag", "noindex, nofollow")
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// IPFilter enforces the deny/allow lists from settings. The deny list applies
// to everything; the allow list, when set, restricts only /admin and /api.
func (s *Server) IPFilter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := net.ParseIP(clientIP(r))
		st := s.Store.Settings(r.Context())
		if tp := strings.TrimSpace(st["security.ip_deny"]); tp != "" && ipMatch(tp, ip) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/admin") || strings.HasPrefix(r.URL.Path, "/api/") {
			if tp := strings.TrimSpace(st["security.ip_allow"]); tp != "" && !ipMatch(tp, ip) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ipMatch reports whether ip is covered by a comma/space separated list of
// literal IPs or CIDR prefixes.
func ipMatch(list string, ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, tok := range strings.FieldsFunc(list, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	}) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if strings.Contains(tok, "/") {
			if _, netw, err := net.ParseCIDR(tok); err == nil && netw.Contains(ip) {
				return true
			}
			continue
		}
		if other := net.ParseIP(tok); other != nil && other.Equal(ip) {
			return true
		}
	}
	return false
}

// Recoverer converts panics into 500 responses without leaking internals.
func (s *Server) Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.Logger.Error("panic recovered", "err", rec, "path", r.URL.Path, "request_id", requestID(r), "stack", string(debug.Stack()))
				if !strings.HasPrefix(r.URL.Path, "/api/") {
					p := s.Render.ErrorPage(r.Context(), 500, "服务器遇到了一点问题，请稍后重试。")
					_ = s.Render.Render(r.Context(), w, "layout.html", p)
					return
				}
				writeError(w, http.StatusInternalServerError, "internal_error", "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// AccessLog writes one structured line per request.
func (s *Server) AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusWriter{ResponseWriter: w, status: 200}
		metrics.IncInflight()
		defer metrics.DecInflight()
		next.ServeHTTP(ww, r)
		dur := time.Since(start)
		if r.URL.Path != "/metrics" {
			metrics.Observe(ww.status, dur)
			if metrics.RecordSlowRequest(r.Method, r.URL.Path, ww.status, dur) {
				s.Logger.Warn("slow request",
					"method", r.Method, "path", r.URL.Path, "status", ww.status,
					"dur_ms", dur.Milliseconds(), "request_id", requestID(r))
			}
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/themes/") {
			return
		}
		s.Logger.Info("http",
			"method", r.Method, "path", r.URL.Path, "status", ww.status,
			"dur_ms", dur.Milliseconds(), "ip", clientIP(r), "request_id", requestID(r))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// LoadSession attaches the current user (if any) to the request context and
// makes sure a CSRF cookie exists for anonymous visitors.
func (s *Server) LoadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sess *model.Session
		if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
			var s0 *model.Session
			var u0 *model.User
			if s.redisSessionEnabled(r.Context()) {
				if rs, ru, ok := s.redisSessionGet(r.Context(), c.Value); ok {
					s0, u0 = rs, ru
				}
			}
			if s0 == nil {
				if ds, du, err0 := s.Store.SessionByToken(r.Context(), c.Value); err0 == nil && du != nil {
					s0, u0 = ds, du
					s.redisSessionPut(r.Context(), c.Value, s0, u0)
				}
			}
			if s0 != nil && u0 != nil {
				if u0.Status == "active" {
					sess = s0
					r = r.WithContext(context.WithValue(r.Context(), ctxUser, u0))
				}
			}
		}
		if sess != nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxSession, sess))
		}
		// Bearer tokens authenticate scripts and integrations. They never use
		// cookies, so the CSRF middleware treats them as exempt.
		if sess == nil {
			if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
				plain := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
				if u, tok, err := s.Store.UserByAPIToken(r.Context(), plain); err == nil && u != nil {
					r = r.WithContext(context.WithValue(r.Context(), ctxUser, u))
					r = r.WithContext(context.WithValue(r.Context(), ctxAPIToken, tok))
				}
			}
		}
		if _, err := r.Cookie(CSRFCookie); err != nil && r.Method == http.MethodGet {
			token := randomHex(20)
			http.SetCookie(w, &http.Cookie{
				Name: CSRFCookie, Value: token, Path: "/", HttpOnly: false,
				SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure,
				MaxAge: 60 * 60 * 24 * 30,
			})
			r = r.WithContext(context.WithValue(r.Context(), csrfCookieCtx, token))
		}
		next.ServeHTTP(w, r)
	})
}

const csrfCookieCtx ctxKey = 100

// CSRF validates the double-submit token for state changing requests.
func (s *Server) CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		token := r.Header.Get("X-CSRF-Token")
		if token == "" {
			token = r.FormValue("csrf")
		}
		sess := sessionFrom(r)
		if sess == nil && apiTokenFrom(r) != nil {
			// CSRF protects cookie based sessions; bearer tokens are sent
			// explicitly by the client and are not ambient credentials.
			next.ServeHTTP(w, r)
			return
		}
		if sess != nil {
			if subtle.ConstantTimeCompare([]byte(token), []byte(sess.CSRF)) != 1 {
				writeError(w, http.StatusForbidden, "csrf_invalid", "安全校验失败，请刷新页面后重试")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie(CSRFCookie)
		if err != nil || subtle.ConstantTimeCompare([]byte(token), []byte(cookie.Value)) != 1 {
			writeError(w, http.StatusForbidden, "csrf_invalid", "安全校验失败，请刷新页面后重试")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAuth rejects unauthenticated API calls.
func (s *Server) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r) == nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequirePerm checks one permission for API calls.
func (s *Server) RequirePerm(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := userFrom(r)
			if u == nil {
				writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录")
				return
			}
			if !auth.Can(u.Role, perm) {
				writeError(w, http.StatusForbidden, "forbidden", "没有权限执行该操作")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func nonceFrom(r *http.Request) string {
	v, _ := r.Context().Value(ctxNonce).(string)
	return v
}

func sessionFrom(r *http.Request) *model.Session {
	s, _ := r.Context().Value(ctxSession).(*model.Session)
	return s
}

func userFrom(r *http.Request) *model.User {
	u, _ := r.Context().Value(ctxUser).(*model.User)
	return u
}

func apiTokenFrom(r *http.Request) *store.APIToken {
	t, _ := r.Context().Value(ctxAPIToken).(*store.APIToken)
	return t
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// Only trust proxy headers when the direct peer is loopback or on a
	// private network (the reverse proxy / Docker bridge). Clients reaching
	// Kernpad directly cannot spoof their source address with a header.
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			parts := strings.Split(v, ",")
			// The right-most entry is the address appended by our immediate
			// reverse proxy; earlier entries are client-controlled.
			if last := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(last) != nil {
				return last
			}
		}
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(v) != nil {
			return v
		}
	}
	return host
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// --- small HTTP helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("请求格式不正确：%s", err.Error())
	}
	return nil
}

func intParam(r *http.Request, name string, def int) int {
	v := chi.URLParam(r, name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func qInt(r *http.Request, name string, def int) int {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func qBool(r *http.Request, name string) bool {
	v := strings.ToLower(r.URL.Query().Get(name))
	return v == "1" || v == "true" || v == "yes"
}

func qStr(r *http.Request, name string) string {
	return strings.TrimSpace(r.URL.Query().Get(name))
}

// audit writes an audit log entry, ignoring failures.
func (s *Server) audit(r *http.Request, action, objType, objID, detail string) {
	ctx := context.Background()
	var u *model.User
	ip, ua := "", ""
	if r != nil {
		ctx = r.Context()
		u = userFrom(r)
		ip = clientIP(r)
		ua = r.UserAgent()
	}
	uid, name := "", "匿名"
	if u != nil {
		uid, name = u.ID, u.Name()
	}
	if err := s.Store.Audit(ctx, &model.Audit{
		UserID: uid, Username: name, Action: action,
		ObjectType: objType, ObjectID: objID, Detail: detail,
		IP: ip, UA: ua,
	}); err != nil {
		s.Logger.Warn("audit failed", "err", err, "action", action)
	}
	s.purgeCacheOnAuditCtx(ctx, action)
}

// pageParams clamps pagination input.
func pageParams(r *http.Request, defSize int) (page, size int) {
	page = qInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	size = qInt(r, "size", defSize)
	if size < 1 || size > 100 {
		size = defSize
	}
	return
}

// permalinkModeMiddleware mirrors seo.permalink_mode into model so theme
// templates using Content.URL() follow the configured permalink style.
func (s *Server) permalinkModeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		model.SetPermalinkIDMode(s.Store.Settings(r.Context())["seo.permalink_mode"] == "id")
		next.ServeHTTP(w, r)
	})
}
