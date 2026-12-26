package server

import (
	"net/http"
	"strings"

	"kernpad/internal/auth"
	"kernpad/internal/render"
)

const previewThemeCookie = "kp_preview_theme"

// previewThemeID returns the theme id being previewed by the current editor,
// or "" when preview mode is off / the user no longer has theme access.
func (s *Server) previewThemeID(r *http.Request) string {
	ck, err := r.Cookie(previewThemeCookie)
	if err != nil || strings.TrimSpace(ck.Value) == "" {
		return ""
	}
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermThemeManage) {
		return ""
	}
	if s.Themes.Get(ck.Value) == nil {
		return ""
	}
	return ck.Value
}

// apiThemePreview turns on front-end theme preview for the current editor.
// GET /api/v1/themes/{id}/preview
func (s *Server) apiThemePreview(w http.ResponseWriter, r *http.Request) {
	id := routeParam(r, "id")
	if s.Themes.Get(id) == nil {
		writeError(w, http.StatusNotFound, "theme_not_found", "主题不存在")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     previewThemeCookie,
		Value:    id,
		Path:     "/",
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preview": id})
}

// apiThemePreviewExit clears preview mode.
func (s *Server) apiThemePreviewExit(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: previewThemeCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// applyPreviewTheme switches the page theme when preview mode is active.
func (s *Server) applyPreviewTheme(r *http.Request, p *render.Page) {
	if id := s.themeForRequest(r); id != "" {
		if t := s.Themes.Get(id); t != nil {
			p.PreviewTheme = t.Name
		}
	}
}

// handlePreviewExit clears theme preview and returns to the site.
func (s *Server) handlePreviewExit(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: previewThemeCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
