package server

import (
	"net"
	"net/http"
	"strings"
)

// canonicalRedirect enforces site.canonical_host and site.https_redirect.
// It runs after installGate so settings are available, and skips health
// probes and ACME challenges so external checks never get redirected.
func (s *Server) canonicalRedirect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Store == nil || !s.Store.Installed(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if p == "/healthz" || strings.HasPrefix(p, "/.well-known/") {
			next.ServeHTTP(w, r)
			return
		}
		settings := s.Store.Settings(r.Context())
		host := requestHost(r)
		if isLocalHost(host) {
			next.ServeHTTP(w, r)
			return
		}
		proto := "http"
		if r.TLS != nil {
			proto = "https"
		}
		if xf := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); xf != "" {
			proto = strings.ToLower(xf)
		}
		forceHTTPS := settings["site.https_redirect"] == "1"
		canonical := strings.TrimSpace(settings["site.canonical_host"])

		target := ""
		if canonical != "" && !strings.EqualFold(host, canonical) {
			scheme := proto
			if forceHTTPS {
				scheme = "https"
			}
			target = scheme + "://" + canonical + r.URL.RequestURI()
		} else if forceHTTPS && proto != "https" {
			target = "https://" + host + r.URL.RequestURI()
		}
		if target != "" {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requestHost(r *http.Request) string {
	h := r.Host
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}

func isLocalHost(host string) bool {
	if host == "" || host == "localhost" || host == "::1" || host == "[::1]" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.HasPrefix(host, "127.")
}
