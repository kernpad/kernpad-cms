package server

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/theme"
)

type themeFileListResponse struct {
	ID    string            `json:"id"`
	Files []theme.ThemeFile `json:"files"`
}

// apiThemeFiles lists the editable files of a theme.
func (s *Server) apiThemeFiles(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.Themes.Get(id) == nil {
		writeError(w, http.StatusNotFound, "theme_not_found", "主题不存在")
		return
	}
	files, err := s.Themes.Files(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "theme_files_unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, themeFileListResponse{ID: id, Files: files})
}

// apiThemeFileRead returns one file's content.
func (s *Server) apiThemeFileRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	rel := r.URL.Query().Get("path")
	data, err := s.Themes.ReadFile(id, rel)
	if err != nil {
		writeError(w, http.StatusBadRequest, "theme_file_read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": rel, "content": string(data), "size": len(data)})
}

// apiThemeFileWrite saves one file after server-side validation.
func (s *Server) apiThemeFileWrite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(body.Content) > theme.MaxThemeFileSize {
		writeError(w, http.StatusRequestEntityTooLarge, "theme_file_too_large", "文件超过 512 KB")
		return
	}
	if err := s.Themes.WriteFile(id, body.Path, []byte(body.Content)); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "theme_file_invalid", err.Error())
		return
	}
	s.audit(r, "theme.file_edit", "theme", id, "编辑主题文件 "+body.Path)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": body.Path})
}

// apiThemeFileRestore restores one file (or the whole theme) from the built-in copy.
func (s *Server) apiThemeFileRestore(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if err := s.Themes.RestoreFile(id, body.Path); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "theme_restore_failed", err.Error())
		return
	}
	if body.Path == "" {
		s.audit(r, "theme.restore", "theme", id, "恢复内置主题文件 "+id)
	} else {
		s.audit(r, "theme.file_restore", "theme", id, "恢复主题文件 "+body.Path)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": body.Path})
}

// apiThemeReload re-reads all themes from disk.
func (s *Server) apiThemeReload(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Themes.Reload(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "theme_reload_failed", err.Error())
		return
	}
	s.audit(r, "theme.reload", "theme", id, "重新加载主题 "+id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
