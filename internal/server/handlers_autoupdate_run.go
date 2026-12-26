package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"kernpad/internal/auth"
)

// apiPluginAutoUpdateRun triggers one auto-update pass. With ?async=1 it runs
// in the background and progress is polled via /plugins/autoupdate/progress.
func (s *Server) apiPluginAutoUpdateRun(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if !auth.Can(u.Role, auth.PermPluginManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有插件管理权限")
		return
	}
	if s.Store.Settings(r.Context())["plugins.auto_update"] != "1" {
		writeError(w, http.StatusBadRequest, "auto_update_disabled", "自动更新未开启，请先在设置中启用")
		return
	}
	if r.URL.Query().Get("async") == "1" {
		started, msg := s.startAutoUpdate(r.Context())
		if !started {
			writeError(w, http.StatusConflict, "auto_update_running", msg)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started": true})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	sum, err := s.runPluginAutoUpdateLocked(ctx)
	if err != nil {
		writeError(w, http.StatusConflict, "auto_update_running", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": sum})
}

// apiPluginAutoUpdateProgress returns the state of the background run.
func (s *Server) apiPluginAutoUpdateProgress(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermPluginManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有插件管理权限")
		return
	}
	writeJSON(w, http.StatusOK, s.autoStateSnapshot())
}

// apiPluginAutoUpdateStream pushes progress as server-sent events until the
// current run finishes (or the client disconnects).
func (s *Server) apiPluginAutoUpdateStream(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermPluginManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有插件管理权限")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unsupported", "当前连接不支持流式响应")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	for {
		st := s.autoStateSnapshot()
		body, _ := json.Marshal(st)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", body); err != nil {
			return
		}
		fl.Flush()
		if !st.Running && st.FinishedAt != "" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
