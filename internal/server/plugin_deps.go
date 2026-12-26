package server

import (
	"context"
	"regexp"
	"strings"

	"kernpad/internal/plugin"
)

var depIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// installPluginDeps installs required plugins that are not installed yet.
// It walks the "requires" field (comma/space separated, optional version
// constraints like "audit-log>=1.2"). Missing packages are pulled from the
// configured catalogs; failures are reported but never uninstall the caller.
func (s *Server) installPluginDeps(ctx context.Context, id string, depth int) []string {
	if s.Plugins == nil || depth > 3 {
		return nil
	}
	mf, err := s.Plugins.ManifestOf(id)
	if err != nil || strings.TrimSpace(mf.Requires) == "" {
		return nil
	}
	var warnings []string
	for _, raw := range strings.FieldsFunc(mf.Requires, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n'
	}) {
		dep := strings.TrimSpace(raw)
		if i := strings.IndexAny(dep, "<>=^~"); i > 0 {
			dep = strings.TrimSpace(dep[:i])
		}
		if dep == "" || dep == id || !depIDRe.MatchString(dep) {
			continue
		}
		if _, err := s.Store.PluginByID(ctx, dep); err == nil {
			continue
		}
		if _, err := s.Plugins.InstallFromCatalog(ctx, dep); err != nil {
			warnings = append(warnings, dep+": "+err.Error())
			continue
		}
		if s.Logger != nil {
			s.Logger.Info("已自动安装插件依赖", "plugin", id, "dependency", dep)
		}
		warnings = append(warnings, s.installPluginDeps(ctx, dep, depth+1)...)
	}
	return warnings
}

var _ = plugin.PluginAPI
