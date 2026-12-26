package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

var uploadTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
}

// handleUploadFile serves comment attachments from data/uploads. Only known
// raster image extensions are served, and the path is resolved inside the
// uploads root so traversal cannot escape it.
func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/")
	if rel == "" || strings.Contains(rel, "..") {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(path.Ext(rel))
	ct, ok := uploadTypes[ext]
	if !ok {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.Cfg.DataDir, "uploads", filepath.FromSlash(rel))
	abs, err := filepath.Abs(full)
	if err != nil || !strings.HasPrefix(abs, filepath.Join(s.Cfg.DataDir, "uploads")) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, st.Name(), st.ModTime().UTC().Truncate(time.Second), f)
}
