package server

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/model"
)

// apiContentPullSource replaces a translation's body with the current source
// body (useful after the source was updated).
func (s *Server) apiContentPullSource(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	group := c.GroupID
	if group == "" {
		group = c.ID
	}
	siblings, err := s.Store.Translations(r.Context(), group, c.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	var src *model.Content
	for _, t := range siblings {
		if normalizeLang(t.Lang) != normalizeLang(c.Lang) {
			src = t
			break
		}
	}
	if src == nil {
		writeError(w, http.StatusNotFound, "source_not_found", "找不到原文")
		return
	}
	c.ContentRaw = src.ContentRaw
	c.Excerpt = src.Excerpt
	c.SEOTitle = src.SEOTitle
	c.SEODescription = src.SEODescription
	if err := s.Store.UpdateContent(r.Context(), c, c.Version, "同步原文正文"); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "content.pull_source", c.Type, c.ID, fmt.Sprintf("from %s", src.ID))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "content_raw": c.ContentRaw, "version": c.Version, "source_id": src.ID, "by": u.ID})
}

// apiSearchExportStream writes the search report as CSV.
func (s *Server) apiSearchExport(w http.ResponseWriter, r *http.Request) {
	days := atoiDefault(r.URL.Query().Get("days"), 30)
	rep, err := s.Store.SearchReport(r.Context(), days)
	if err != nil {
		storeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=kernpad-search-%dd.csv", days))
	_, _ = w.Write([]byte("\ufeffkind,query,count\n"))
	for _, it := range rep.Top {
		_, _ = fmt.Fprintf(w, "top,%q,%d\n", it.Label, it.Count)
	}
	for _, it := range rep.ZeroTop {
		_, _ = fmt.Fprintf(w, "zero,%q,%d\n", it.Label, it.Count)
	}
}
