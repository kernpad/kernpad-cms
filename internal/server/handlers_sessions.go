package server

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

type sessionRow struct {
	ID         string `json:"id"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	Current    bool   `json:"current"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at"`
	ExpiresAt  string `json:"expires_at"`
}

// apiSessionList lists the caller's own sessions for the security page.
func (s *Server) apiSessionList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	cur := sessionFrom(r)
	items, err := s.Store.ListUserSessions(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	out := make([]sessionRow, 0, len(items))
	for _, it := range items {
		out = append(out, sessionRow{
			ID:         it.ID,
			IP:         it.IP,
			UserAgent:  it.UserAgent,
			Current:    cur != nil && cur.ID == it.ID,
			CreatedAt:  it.CreatedAt.Format(time.RFC3339),
			LastSeenAt: it.LastSeenAt.Format(time.RFC3339),
			ExpiresAt:  it.ExpiresAt.Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// apiSessionRevoke logs out one of the caller's other sessions.
func (s *Server) apiSessionRevoke(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	cur := sessionFrom(r)
	id := chi.URLParam(r, "id")
	if cur != nil && cur.ID == id {
		writeError(w, http.StatusBadRequest, "current_session", "不能踢出当前会话，请直接退出登录")
		return
	}
	if err := s.Store.DeleteSessionByID(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "会话不存在或已失效")
		return
	}
	s.audit(r, "auth.session_revoke", id, "", "踢出会话")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiSessionRevokeOthers signs out every session except the current one.
func (s *Server) apiSessionRevokeOthers(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	cur := sessionFrom(r)
	if cur == nil {
		writeError(w, http.StatusBadRequest, "no_session", "当前没有登录会话")
		return
	}
	n, err := s.Store.DeleteOtherSessions(r.Context(), u.ID, cur.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "auth.session_revoke_others", u.ID, "", "踢出其他会话")
	writeJSON(w, http.StatusOK, map[string]any{"revoked": n})
}
