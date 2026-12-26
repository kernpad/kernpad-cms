package server

import (
	"net/http"
	"strings"

	"kernpad/internal/auth"
)

// apiMarketRatingPeople lists every rating of one target (admin only).
func (s *Server) apiMarketRatingPeople(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有管理权限")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	target := strings.TrimSpace(r.URL.Query().Get("target_id"))
	if (kind != "plugin" && kind != "theme") || target == "" {
		writeError(w, http.StatusBadRequest, "bad_params", "需要 kind 与 target_id")
		return
	}
	items, err := s.Store.MarketRatingPeople(r.Context(), kind, target)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ratings_failed", "读取评分明细失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
