package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"kernpad/internal/model"
	"kernpad/internal/store"
)

// pluginUpdateActions maps the UI filter value to audit actions.
func pluginUpdateActions(filter string) []string {
	switch filter {
	case "success":
		return []string{"plugin.autoupdate"}
	case "failed":
		return []string{"plugin.autoupdate.failed"}
	case "rollback":
		return []string{"plugin.autoupdate.rollback"}
	case "skipped":
		return []string{"plugin.autoupdate.skipped"}
	default:
		return []string{"plugin.autoupdate", "plugin.autoupdate.failed", "plugin.autoupdate.rollback", "plugin.autoupdate.skipped"}
	}
}

func (s *Server) loadPluginUpdates(ctx context.Context, filter string) ([]model.Audit, error) {
	all := make([]model.Audit, 0)
	for _, action := range pluginUpdateActions(filter) {
		items, _, err := s.Store.ListAudit(ctx, store.AuditFilter{Action: action, Size: 50})
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.After(all[j].CreatedAt) })
	if len(all) > 50 {
		all = all[:50]
	}
	return all, nil
}

// apiPluginUpdates returns recent automatic update records (success + failure),
// derived from the audit log.
func (s *Server) apiPluginUpdates(w http.ResponseWriter, r *http.Request) {
	items, err := s.loadPluginUpdates(r.Context(), r.URL.Query().Get("action"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "audit_failed", "读取更新记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// apiPluginUpdatesCSV exports the filtered update records as CSV.
func (s *Server) apiPluginUpdatesCSV(w http.ResponseWriter, r *http.Request) {
	items, err := s.loadPluginUpdates(r.Context(), r.URL.Query().Get("action"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "audit_failed", "读取更新记录失败")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="plugin-updates.csv"`)
	var b strings.Builder
	b.WriteString("\xEF\xBB\xBF")
	b.WriteString("时间,动作,插件,详情\n")
	for _, it := range items {
		fmt.Fprintf(&b, "%s,%s,%s,%s\n",
			it.CreatedAt.Format("2006-01-02 15:04:05"),
			csvCell(it.Action), csvCell(it.ObjectID), csvCell(it.Detail))
	}
	_, _ = w.Write([]byte(b.String()))
}

func csvCell(v string) string {
	if !strings.ContainsAny(v, ",\"\n") {
		return v
	}
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}
