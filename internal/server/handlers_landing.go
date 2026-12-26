package server

import (
	"net/http"

	"kernpad/internal/model"
	"kernpad/internal/render"
)

// apiPageTemplates lists the landing layouts a page can use.
func (s *Server) apiPageTemplates(w http.ResponseWriter, r *http.Request) {
	items := []map[string]string{
		{"id": "default", "name": "默认页面", "description": "使用当前主题的 page.html 渲染，与全站风格一致。"},
	}
	if s.Landing != nil {
		for _, t := range s.Landing.Templates() {
			items = append(items, map[string]string{"id": t.ID, "name": t.Name, "description": t.Description})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// validPageTemplate reports whether id is a known page/landing template.
func (s *Server) validPageTemplate(id string) bool {
	switch id {
	case "", "default", "page.html":
		return true
	}
	return s.Landing != nil && s.Landing.Has(id)
}

func firstLandingDescription(c *model.Content, p *render.Page) string {
	if c.SEODescription != "" {
		return c.SEODescription
	}
	if p.Site.Tagline != "" {
		return p.Site.Tagline
	}
	return p.Site.Description
}
