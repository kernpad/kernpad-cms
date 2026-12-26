package server

import (
	"context"
	"net/http"

	"kernpad/internal/auth"
	"kernpad/internal/plugin"
)

// UpdateCandidate is one plugin that the auto-updater would upgrade.
type UpdateCandidate struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	From       string `json:"from"`
	To         string `json:"to"`
	Enabled    bool   `json:"enabled"`
	Compatible bool   `json:"compatible"`
	Requires   string `json:"requires,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// candidateCompat prefers the manifest inside the package; it falls back to
// the catalog's requires when the package cannot be read (remote sources).
func (s *Server) candidateCompat(ctx context.Context, item plugin.CatalogEntry) (bool, string, string) {
	requires := item.Requires
	if mf, err := s.Plugins.PackageManifest(item.ID); err == nil {
		if mf.Requires != "" {
			requires = mf.Requires
		}
		if mf.API > plugin.PluginAPI {
			return false, requires, "插件 API v" + itoa(mf.API) + "，当前仅支持 v1"
		}
	} else if item.Source != "" && item.PackageURL != "" {
		// remote package: only the catalog metadata is available
	}
	if requires != "" && !versionAtLeast(s.Version, requires) {
		return false, requires, "需要 Kernpad " + requires + "，当前 " + s.Version
	}
	return true, requires, ""
}

// checkPluginUpdates performs a dry run of the auto-updater: it lists the
// enabled plugins that currently have a newer catalog version, without
// changing anything.
func (s *Server) checkPluginUpdates(ctx context.Context, includeDisabled bool) []UpdateCandidate {
	out := make([]UpdateCandidate, 0)
	if s.Plugins == nil {
		return out
	}
	cat, err := s.Plugins.Catalog(ctx)
	if err != nil {
		return out
	}
	installed, err := s.Store.ListPlugins(ctx)
	if err != nil {
		return out
	}
	enabled := map[string]bool{}
	current := map[string]string{}
	for _, p := range installed {
		enabled[p.ID] = p.Enabled
		current[p.ID] = p.Version
	}
	for _, item := range cat {
		if !item.HasUpdate || !item.Installed {
			continue
		}
		if !includeDisabled && !enabled[item.ID] {
			continue
		}
		compatible, requires, reason := s.candidateCompat(ctx, item)
		out = append(out, UpdateCandidate{
			ID: item.ID, Name: item.Name, From: current[item.ID], To: item.Version, Enabled: enabled[item.ID],
			Compatible: compatible, Requires: requires, Reason: reason,
		})
	}
	return out
}

// apiPluginAutoUpdateCheck is the admin "dry run" endpoint.
func (s *Server) apiPluginAutoUpdateCheck(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermPluginManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有插件管理权限")
		return
	}
	all := r.URL.Query().Get("all") == "1"
	items := s.checkPluginUpdates(r.Context(), all)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":         s.Store.Settings(r.Context())["plugins.auto_update"] == "1",
		"candidates":      items,
		"checked_plugins": len(items),
	})
}
