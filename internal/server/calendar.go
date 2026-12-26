package server

import (
	"net/http"
	"time"
)

// apiContentCalendar returns scheduled/draft items with publish_at in a range.
func (s *Server) apiContentCalendar(w http.ResponseWriter, r *http.Request) {
	fromRaw := r.URL.Query().Get("from")
	toRaw := r.URL.Query().Get("to")
	if fromRaw == "" || toRaw == "" {
		now := time.Now()
		from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		to := from.AddDate(0, 1, 0)
		fromRaw, toRaw = from.Format("2006-01-02"), to.Format("2006-01-02")
	}
	from, err := time.ParseInLocation("2006-01-02", fromRaw, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_range", "from 需要 YYYY-MM-DD")
		return
	}
	to, err := time.ParseInLocation("2006-01-02", toRaw, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_range", "to 需要 YYYY-MM-DD")
		return
	}
	if !to.After(from) || to.Sub(from) > 62*24*time.Hour {
		writeError(w, http.StatusBadRequest, "bad_range", "时间范围需在 62 天以内")
		return
	}
	items, err := s.Store.Calendar(r.Context(), from, to)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from":  from.Format(time.RFC3339),
		"to":    to.Format(time.RFC3339),
		"items": items,
	})
}
