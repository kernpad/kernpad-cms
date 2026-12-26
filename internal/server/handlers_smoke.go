package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"kernpad/internal/model"
)

// ensureSmokeToken loads (or creates) the shared secret used by the server-side
// daily smoke script when it reports a failure.
func ensureSmokeToken(dataDir string) string {
	p := filepath.Join(dataDir, "smoke.token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b))
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	tok := hex.EncodeToString(buf)
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.WriteFile(p, []byte(tok), 0o600)
	return tok
}

// apiSmokeReport accepts a failure report from the local smoke script. It is
// authenticated by a per-install token file instead of a session so the timer
// can run without credentials.
func (s *Server) apiSmokeReport(w http.ResponseWriter, r *http.Request) {
	if s.smokeToken == "" {
		writeError(w, http.StatusServiceUnavailable, "disabled", "smoke token not initialized")
		return
	}
	got := strings.TrimSpace(r.Header.Get("X-Kernpad-Smoke-Token"))
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.smokeToken)) != 1 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "bad smoke token")
		return
	}
	var req struct {
		Host   string   `json:"host"`
		Failed []string `json:"failed"`
		Note   string   `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.Failed) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "alerted": false})
		return
	}
	text := "每日体检失败：" + strings.Join(req.Failed, "；")
	if req.Host != "" {
		text = "[" + req.Host + "] " + text
	}
	s.notifyIMEvent(r.Context(), "smoke", text)
	s.addAdminNotifications(r.Context(), "smoke_failed", "每日体检失败", text, "/admin/ops?tab=health")
	s.Logger.Warn("smoke report", "host", req.Host, "failed", len(req.Failed), "note", req.Note)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "alerted": true, "count": len(req.Failed)})
}

// addAdminNotifications fans a small notice out to every active super admin.
func (s *Server) addAdminNotifications(ctx context.Context, kind, title, body, link string) {
	users, err := s.Store.ListUsers(ctx, "", 200)
	if err != nil {
		return
	}
	for _, u := range users {
		if u.Role != model.RoleSuperAdmin || u.Status != "active" {
			continue
		}
		_ = s.Store.AddNotification(ctx, u.ID, kind, title, body, link)
	}
}
