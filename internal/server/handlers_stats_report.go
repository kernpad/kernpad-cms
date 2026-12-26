package server

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"time"
)

// apiStatsReport returns the extended traffic report used by the admin
// analytics page: summary counters, a daily trend, top content and sources.
func (s *Server) apiStatsReport(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 90 {
			days = n
		}
	}
	ov, err := s.Store.StatsOverview(r.Context(), days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stats_failed", err.Error())
		return
	}
	var comments, content int
	_ = s.Store.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM kp_comments WHERE status<>'trash'").Scan(&comments)
	_ = s.Store.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM kp_content WHERE status<>'trash'").Scan(&content)

	trend := make([]map[string]any, 0, len(ov.Series))
	for _, p := range ov.Series {
		trend = append(trend, map[string]any{"date": p.Day, "views": p.Views, "visitors": p.Uniques})
	}
	top := make([]map[string]any, 0, len(ov.Top))
	for _, t := range ov.Top {
		top = append(top, map[string]any{"id": t.ID, "title": t.Title, "views": t.Views})
	}
	sources := make([]map[string]any, 0, len(ov.Refs))
	for _, ref := range ov.Refs {
		sources = append(sources, map[string]any{"source": ref.Host, "views": ref.Views})
	}
	from := time.Now().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	writeJSON(w, http.StatusOK, map[string]any{
		"days":    days,
		"from":    from,
		"to":      time.Now().Format("2006-01-02"),
		"summary": map[string]any{"views": ov.Views, "visitors": ov.Uniques, "comments": comments, "content": content},
		"trend":   trend,
		"top":     top,
		"sources": sources,
	})
}

// apiStatsExport streams the same report as a CSV attachment.
func (s *Server) apiStatsExport(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 90 {
			days = n
		}
	}
	ov, err := s.Store.StatsOverview(r.Context(), days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stats_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kernpad-stats-`+time.Now().Format("20060102")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	defer cw.Flush()
	_ = cw.Write([]string{"# summary", "views", "visitors", "days"})
	_ = cw.Write([]string{"# total", strconv.FormatInt(ov.Views, 10), strconv.FormatInt(ov.Uniques, 10), strconv.Itoa(days)})
	_ = cw.Write([]string{"date", "views", "visitors"})
	for _, p := range ov.Series {
		_ = cw.Write([]string{p.Day, strconv.FormatInt(p.Views, 10), strconv.FormatInt(p.Uniques, 10)})
	}
	_ = cw.Write([]string{})
	_ = cw.Write([]string{"content_id", "title", "views"})
	for _, t := range ov.Top {
		_ = cw.Write([]string{t.ID, t.Title, strconv.FormatInt(t.Views, 10)})
	}
	_ = cw.Write([]string{})
	_ = cw.Write([]string{"source", "views"})
	for _, ref := range ov.Refs {
		_ = cw.Write([]string{ref.Host, strconv.FormatInt(ref.Views, 10)})
	}
}
