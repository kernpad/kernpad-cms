package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

func (s *Server) apiKMSStatus(w http.ResponseWriter, r *http.Request) {
	set := s.Store.Settings(r.Context())
	st := s.Store.KMSStatus()
	st["setting_enabled"] = set["security.kms_enabled"] == "1"
	st["setting_url"] = set["security.kms_url"]
	st["setting_key_id"] = set["security.kms_key_id"]
	st["setting_token_set"] = strings.TrimSpace(set["security.kms_token"]) != ""
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) apiKMSEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Token   string `json:"token"`
		KeyID   string `json:"key_id"`
		KeyMode string `json:"key_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	set := s.Store.Settings(r.Context())
	if strings.TrimSpace(req.URL) == "" {
		req.URL = set["security.kms_url"]
	}
	if strings.TrimSpace(req.Token) == "" || req.Token == "********" {
		req.Token = set["security.kms_token"]
	}
	if strings.TrimSpace(req.KeyID) == "" {
		req.KeyID = set["security.kms_key_id"]
	}
	if err := s.Store.EnableKMS(r.Context(), req.URL, req.Token, req.KeyID); err != nil {
		writeError(w, http.StatusBadRequest, "kms_failed", err.Error())
		return
	}
	_ = s.Store.SetSettings(r.Context(), map[string]string{
		"security.kms_enabled": "1", "security.kms_url": strings.TrimSpace(req.URL),
		"security.kms_token": strings.TrimSpace(req.Token), "security.kms_key_id": strings.TrimSpace(req.KeyID),
	})
	s.audit(r, "kms_enable", "security", "", "启用 KMS 包裹设置主密钥")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.Store.KMSStatus()})
}

func (s *Server) apiKMSDisable(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DisableKMS(); err != nil {
		writeError(w, http.StatusInternalServerError, "kms_failed", err.Error())
		return
	}
	_ = s.Store.SetSettings(r.Context(), map[string]string{"security.kms_enabled": "0"})
	s.audit(r, "kms_disable", "security", "", "停用 KMS，继续使用本地 settings.key")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.Store.KMSStatus()})
}

func (s *Server) apiRedisStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.redisStatus(r.Context()))
}

func (s *Server) apiRedisTest(w http.ResponseWriter, r *http.Request) {
	cl, err := s.redisClient(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, "redis_failed", err.Error())
		return
	}
	if err := cl.Ping(); err != nil {
		writeError(w, http.StatusBadRequest, "redis_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.redisStatus(r.Context()))
}
