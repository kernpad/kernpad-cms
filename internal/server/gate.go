package server

import (
	"net/http"
	"strings"
)

// installGate sends visitors to the install wizard until the site is set up.
func (s *Server) installGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.notInstalled() {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		for _, prefix := range []string{"/install", "/api/v1/install", "/api/v1/themes", "/api/v1/auth/login",
			"/admin", "/assets/", "/themes/", "/media/", "/favicon.ico", "/robots.txt", "/healthz"} {
			if p == prefix || strings.HasPrefix(p, prefix) {
				next.ServeHTTP(w, r)
				return
			}
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, "/install", http.StatusSeeOther)
			return
		}
		writeError(w, http.StatusPreconditionRequired, "not_installed", "站点尚未安装，请先访问 /install 完成初始化")
	})
}
