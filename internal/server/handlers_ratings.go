package server

import (
	"net/http"
	"strconv"
	"strings"

	"kernpad/internal/auth"
)

// apiMarketRatings lists plugin/theme ratings, including the caller's score.
func (s *Server) apiMarketRatings(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind != "plugin" && kind != "theme" {
		writeError(w, http.StatusBadRequest, "bad_kind", "kind 只能是 plugin 或 theme")
		return
	}
	u := userFrom(r)
	items, err := s.Store.MarketRatings(r.Context(), kind, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ratings_failed", "读取评分失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// apiMarketRate stores one 1-5 score for a plugin/theme.
func (s *Server) apiMarketRate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind     string `json:"kind"`
		TargetID string `json:"target_id"`
		Score    int    `json:"score"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	in.Kind = strings.TrimSpace(in.Kind)
	in.TargetID = strings.TrimSpace(in.TargetID)
	if in.Kind != "plugin" && in.Kind != "theme" {
		writeError(w, http.StatusBadRequest, "bad_kind", "kind 只能是 plugin 或 theme")
		return
	}
	if in.TargetID == "" || len(in.TargetID) > 128 {
		writeError(w, http.StatusBadRequest, "bad_target", "缺少 target_id")
		return
	}
	if in.Score < 1 || in.Score > 5 {
		writeError(w, http.StatusBadRequest, "bad_score", "评分必须是 1-5")
		return
	}
	if !s.limiter.Allow("market-rate:"+clientIP(r), 0.2, 10) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "评分太频繁，请稍后再试")
		return
	}
	u := userFrom(r)
	if err := s.Store.RateMarketItem(r.Context(), in.Kind, in.TargetID, u.ID, in.Score); err != nil {
		writeError(w, http.StatusInternalServerError, "rate_failed", "保存评分失败")
		return
	}
	s.audit(r, "market.rate", in.Kind, in.TargetID, "评分 "+strconv.Itoa(in.Score))
	summary, _ := s.Store.MarketRatings(r.Context(), in.Kind, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": summary[in.TargetID]})
}

// apiMarketRatingDelete removes one user's rating (admin moderation).
func (s *Server) apiMarketRatingDelete(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u.ID != strings.TrimSpace(r.URL.Query().Get("user_id")) && !auth.Can(u.Role, auth.PermUserManage) {
		writeError(w, http.StatusForbidden, "forbidden", "只能删除自己的评分")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	target := strings.TrimSpace(r.URL.Query().Get("target_id"))
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if (kind != "plugin" && kind != "theme") || target == "" || userID == "" {
		writeError(w, http.StatusBadRequest, "bad_params", "需要 kind、target_id、user_id")
		return
	}
	n, err := s.Store.DeleteMarketRating(r.Context(), kind, target, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "delete_failed", "删除评分失败")
		return
	}
	s.audit(r, "market.rate_delete", kind, target, "删除评分 user="+userID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": n})
}
