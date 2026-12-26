package server

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/og"
)

// handleOG serves a generated social card for a post, cached under
// data/cache/og for a day.
func (s *Server) handleOG(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	ctx := r.Context()
	c, err := s.Store.ContentBySlug(ctx, "post", slug)
	if err != nil || c.Type != "post" || c.Status != "published" {
		writeError(w, http.StatusNotFound, "not_found", "content not found")
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "cache", "og")
	_ = os.MkdirAll(dir, 0o755)
	sum := sha1.Sum([]byte(slug))
	name := hex.EncodeToString(sum[:8]) + ".png"
	path := filepath.Join(dir, name)
	if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeFile(w, r, path)
		return
	}
	site := pickText(s.Store.Settings(ctx)["site.title"], "Kernpad")
	png, err := og.Render(site, c.Title, s.siteHost(ctx))
	if err != nil {
		s.Logger.Warn("og render failed", "err", err)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	_ = os.WriteFile(path, png, 0o644)
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(png)
}

// siteHost returns the host used in generated cards.
func (s *Server) siteHost(ctx context.Context) string {
	site := s.Store.Settings(ctx)["site.url"]
	if site == "" {
		return "localhost"
	}
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		return u.Host
	}
	return site
}
