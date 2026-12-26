package server

import (
	"net/http"
	"strconv"
)

// apiStatsFunnel returns views/comments conversion for the analytics page.
func (s *Server) apiStatsFunnel(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 365 {
			days = n
		}
	}
	f, err := s.Store.StatsFunnel(r.Context(), days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stats_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// apiNotifyTest sends a test message to every configured IM channel.
func (s *Server) apiNotifyTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	_ = decodeJSON(r, &body)
	text := body.Text
	if text == "" {
		text = "Kernpad 通知测试：如果你看到这条消息，说明 IM 通道配置正确。"
	}
	if err := s.sendIM(r.Context(), text); err != nil {
		writeError(w, http.StatusBadGateway, "im_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
