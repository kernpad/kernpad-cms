package server

import (
	"net/http"
	"strings"
)

// apiSearchSuggest powers the front-end search box suggestions.
func (s *Server) apiSearchSuggest(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 60 {
		q = q[:60]
	}
	items, err := s.Store.SuggestTitles(r.Context(), q, 8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "suggest_failed", "搜索建议不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
