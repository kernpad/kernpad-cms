package server

import (
	"net/http"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/ids"
	"kernpad/internal/media"
	"kernpad/internal/model"
	"kernpad/internal/storage"
)

func (s *Server) storageConfig(r *http.Request) storage.Config {
	return storage.FromSettings(s.Store.Settings(r.Context()))
}

// apiMediaPresign issues a short-lived PUT URL for direct browser upload.
// POST /api/v1/media/presign {name,size,type}
func (s *Server) apiMediaPresign(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermMediaManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有媒体管理权限")
		return
	}
	var in struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		Type string `json:"type"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	name := strings.TrimSpace(in.Name)
	if media.KindFor(name) == "" {
		writeError(w, http.StatusBadRequest, "unsupported_type", "不支持该文件类型")
		return
	}
	if in.Size <= 0 || in.Size > media.MaxMediaBytes {
		writeError(w, http.StatusBadRequest, "too_large", "文件超过大小限制")
		return
	}
	if err := s.checkMediaQuota(r.Context(), userFrom(r), in.Size); err != nil {
		writeError(w, http.StatusTooManyRequests, "quota_exceeded", err.Error())
		return
	}
	cfg := s.storageConfig(r)
	if !cfg.Enabled() {
		writeError(w, http.StatusBadRequest, "storage_not_configured", "未启用对象存储直传")
		return
	}
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_not_configured", "对象存储配置不完整（需要 endpoint/bucket/密钥/公开前缀）")
		return
	}
	key := cfg.KeyFor(ids.New(), name, time.Now())
	p, err := cfg.PresignPut(key, media.MimeForName(name), 15*time.Minute)
	if err != nil {
		writeError(w, http.StatusBadGateway, "presign_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// apiMediaCommit records an object that the browser already uploaded.
// POST /api/v1/media/commit {key,name,type,size}
func (s *Server) apiMediaCommit(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermMediaManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有媒体管理权限")
		return
	}
	var in struct {
		Key  string `json:"key"`
		Name string `json:"name"`
		Type string `json:"type"`
		Size int64  `json:"size"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := s.checkMediaQuota(r.Context(), userFrom(r), in.Size); err != nil {
		writeError(w, http.StatusTooManyRequests, "quota_exceeded", err.Error())
		return
	}
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_not_configured", "对象存储配置不完整")
		return
	}
	key := strings.TrimLeft(strings.TrimSpace(in.Key), "/")
	if key == "" || strings.Contains(key, "..") || strings.Contains(key, "\\") || strings.HasPrefix(key, "/") {
		writeError(w, http.StatusBadRequest, "bad_key", "非法的对象键")
		return
	}
	prefix := cfg.PathPrefix
	if prefix != "" && !strings.HasPrefix(key, prefix+"/") {
		writeError(w, http.StatusBadRequest, "bad_key", "对象键不在允许的前缀内")
		return
	}
	if media.KindFor(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "unsupported_type", "不支持该文件类型")
		return
	}
	if in.Size <= 0 || in.Size > media.MaxMediaBytes {
		writeError(w, http.StatusBadRequest, "too_large", "文件超过大小限制")
		return
	}
	m := &model.Media{
		Name:      strings.TrimSpace(in.Name),
		Path:      key,
		Mime:      pickText(in.Type, media.MimeForName(in.Name)),
		Size:      in.Size,
		Alt:       "",
		CreatedBy: userFrom(r).ID,
	}
	if err := s.Store.CreateMedia(r.Context(), m); err != nil {
		storeErr(w, err)
		return
	}
	m.URL = cfg.PublicURL(key)
	mediaVariants(cfg, m)
	if _, err := s.Store.CreateJob(r.Context(), "media.derive", map[string]any{"id": m.ID}, time.Now()); err != nil {
		s.Logger.Warn("derive job enqueue failed", "media", m.ID, "err", err)
	}
	s.audit(r, "media.upload", "media", m.ID, "直传 "+m.Name)
	writeJSON(w, http.StatusCreated, m)
}
