package server

import (
	"net/http"
	"strconv"
)

// apiStatsOverview returns the site traffic dashboard payload.
func (s *Server) apiStatsOverview(w http.ResponseWriter, r *http.Request) {
	days := 14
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
	writeJSON(w, http.StatusOK, ov)
}
