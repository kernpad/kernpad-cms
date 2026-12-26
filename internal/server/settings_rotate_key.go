package server

import (
	"errors"
	"net/http"

	"kernpad/internal/store"
)

// apiSettingsRotateKey re-encrypts all secret settings with a fresh settings.key.
func (s *Server) apiSettingsRotateKey(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.RotateSettingsKey(r.Context())
	if err != nil {
		if errors.Is(err, store.ErrSettingsKeyEnv) {
			writeError(w, http.StatusBadRequest, "env_key", "当前使用环境变量 KERNPAD_SETTINGS_KEY，请在环境变量中轮换密钥。")
			return
		}
		writeError(w, http.StatusInternalServerError, "rotate_failed", err.Error())
		return
	}
	s.audit(r, "settings.rotate_key", "settings", "", "轮换设置加密密钥")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rotated": n, "message": "设置加密密钥已轮换，请妥善保存新的 data/settings.key。"})
}
