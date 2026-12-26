package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/media"
)

// handleMediaFile serves uploaded media from the data directory. Request paths
// arrive already stripped of the /media/ prefix.
func (s *Server) handleMediaFile(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/")
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsRune(rel, '\\') {
		http.NotFound(w, r)
		return
	}
	root, err := filepath.Abs(s.Cfg.MediaDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	abs, err := filepath.Abs(full)
	if err != nil || !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	// ?f=thumb&w=300&h=200 serves an on-demand centre crop, cached beside the
	// source file. Width and height are clamped inside media.CropCache.
	if strings.EqualFold(r.URL.Query().Get("f"), "thumb") && media.WebPSource(abs) {
		q := r.URL.Query()
		wx, _ := strconv.Atoi(q.Get("w"))
		hx, _ := strconv.Atoi(q.Get("h"))
		if wx > 0 && hx > 0 {
			dst, st, cerr := media.CropCache(abs, wx, hx)
			if cerr == nil {
				if out, oerr := os.Open(dst); oerr == nil {
					defer out.Close()
					w.Header().Set("Content-Type", "image/jpeg")
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					w.Header().Set("X-Content-Type-Options", "nosniff")
					http.ServeContent(w, r, filepath.Base(dst), st.ModTime(), out)
					return
				}
			}
		}
	}
	// ?f=webp serves a pure-Go WebP derivative of uploaded JPEG/PNG images.
	if strings.EqualFold(r.URL.Query().Get("f"), "webp") && media.WebPSource(abs) {
		dst := media.WebPCachePath(abs)
		st, verr := media.EnsureWebP(abs, dst)
		if verr != nil {
			http.NotFound(w, r)
			return
		}
		out, oerr := os.Open(dst)
		if oerr != nil {
			http.NotFound(w, r)
			return
		}
		defer out.Close()
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Vary", "Accept")
		http.ServeContent(w, r, filepath.Base(dst), st.ModTime(), out)
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	// ULID-named uploads never change, derivatives are regenerated beside them.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

var _ = time.Time{}
