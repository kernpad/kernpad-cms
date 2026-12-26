package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// handleMediaProxy serves private object-storage media via short-lived
// presigned redirects. Public buckets and local storage keep using /media/*.
func (s *Server) handleMediaProxy(w http.ResponseWriter, r *http.Request) {
	cfg := s.storageConfig(r)
	if !cfg.Enabled() || !cfg.Private || !cfg.Ready() {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(chi.URLParam(r, "*"), "/")
	if key == "" || strings.Contains(key, "..") || strings.HasPrefix(key, "/") {
		http.NotFound(w, r)
		return
	}
	signed, err := cfg.PresignGet(key, 10*time.Minute)
	if err != nil {
		http.Error(w, "cannot sign media url", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.Redirect(w, r, signed, http.StatusFound)
}
