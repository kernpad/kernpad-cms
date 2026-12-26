package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// apiNotificationList returns the current user's notification feed.
func (s *Server) apiNotificationList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	items, unread, err := s.Store.ListNotifications(r.Context(), u.ID, 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "unread": unread})
}

func (s *Server) apiNotificationRead(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := s.Store.MarkNotificationRead(r.Context(), u.ID, chi.URLParam(r, "id")); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "通知不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiNotificationReadAll(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := s.Store.MarkAllNotificationsRead(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
