package server

import (
	"bytes"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/media"
)

// apiMediaReplace swaps the bytes behind an existing media record, keeping its
// public URL (and therefore every existing reference) intact.
func (s *Server) apiMediaReplace(w http.ResponseWriter, r *http.Request) {
	if !auth.Can(userFrom(r).Role, auth.PermMediaManage) {
		writeError(w, http.StatusForbidden, "forbidden", "没有媒体管理权限")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxMediaBytes+8<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "too_large", "文件过大或上传格式不正确")
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择要替换的文件")
		return
	}
	defer f.Close()
	item, err := s.Store.MediaByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "媒体不存在")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(f, media.MaxMediaBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "replace_failed", "读取上传文件失败")
		return
	}
	if s.rejectIfUnsafe(w, r, raw) {
		return
	}
	width, height, size, mimeType, err := media.Replace(s.Cfg.MediaDir, item.Path, item.Size, bytes.NewReader(raw))
	if err != nil {
		writeError(w, http.StatusBadRequest, "replace_failed", err.Error())
		return
	}
	if err := s.Store.UpdateMediaFile(r.Context(), item.ID, size, width, height, mimeType); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "media.replace", item.ID, item.Name, "替换媒体文件")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "size": size, "width": width, "height": height, "mime": mimeType})
}
