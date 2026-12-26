package server

import (
	"context"
	"net/url"

	"kernpad/internal/storage"
)

// storageOrigins returns the scheme://host pairs the browser needs for direct
// uploads and for rendering media served from the bucket/CDN. Empty when
// object storage is not enabled.
func (s *Server) storageOrigins(ctx context.Context) []string {
	cfg := storage.FromSettings(s.Store.Settings(ctx))
	if !cfg.Enabled() {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range []string{cfg.Endpoint, cfg.PublicBase} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			continue
		}
		origin := u.Scheme + "://" + u.Host
		if !seen[origin] {
			seen[origin] = true
			out = append(out, origin)
		}
	}
	return out
}
