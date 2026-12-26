package server

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/theme"
)

// apiThemeExport streams a theme as a .zip package.
func (s *Server) apiThemeExport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	data, filename, err := s.Themes.Export(id)
	if err != nil {
		if errors.Is(err, theme.ErrThemeNotFound) {
			writeError(w, http.StatusNotFound, "theme_not_found", "主题不存在")
			return
		}
		writeError(w, http.StatusBadRequest, "theme_export_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
