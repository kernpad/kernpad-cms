package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

// handlePostEn renders /en/posts/{slug} (same renderer, EN canonical).
func (s *Server) handlePostEn(w http.ResponseWriter, r *http.Request) {
	s.handlePost(w, r)
}

// apiContentTranslate creates a draft translation of an existing content item.
func (s *Server) apiContentTranslate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	src, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	var in struct {
		Lang    string `json:"lang"`
		Title   string `json:"title"`
		Publish bool   `json:"publish"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if in.Lang == "" {
		writeError(w, http.StatusBadRequest, "lang_required", "目标语言不能为空")
		return
	}
	group := src.GroupID
	if group == "" {
		group = src.ID
	}
	slug := src.Slug + "-" + strings.ToLower(in.Lang)
	if strings.HasSuffix(src.Slug, "-"+strings.ToLower(in.Lang)) {
		slug = src.Slug
	}
	c := &model.Content{
		ID:             "",
		Type:           src.Type,
		Slug:           slug,
		Title:          pickText(in.Title, src.Title),
		Excerpt:        src.Excerpt,
		ContentRaw:     src.ContentRaw,
		Status:         model.ContentDraft,
		AuthorID:       u.ID,
		Template:       src.Template,
		Lang:           in.Lang,
		GroupID:        group,
		SEOTitle:       src.SEOTitle,
		SEODescription: src.SEODescription,
		CoverMediaID:   src.CoverMediaID,
	}
	if in.Publish && auth.Can(u.Role, auth.PermContentPublish) {
		c.Status = model.ContentPublished
		c.PublishedAt = timePtr(time.Now())
	}
	if err := s.Store.CreateContent(r.Context(), c); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "content.translate", c.Type, c.ID, in.Lang)
	writeJSON(w, http.StatusCreated, map[string]any{"id": c.ID, "lang": c.Lang})
}

// apiContentTranslations lists sibling translations.
func (s *Server) apiContentTranslations(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	group := c.GroupID
	if group == "" {
		group = c.ID
	}
	items, err := s.Store.Translations(r.Context(), group, c.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := []map[string]any{{"id": c.ID, "lang": c.Lang, "slug": c.Slug, "title": c.Title, "stale": false, "updated_at": c.UpdatedAt.Format(time.RFC3339)}}
	for _, t := range items {
		stale := t.UpdatedAt.Before(c.UpdatedAt)
		out = append(out, map[string]any{"id": t.ID, "lang": t.Lang, "slug": t.Slug, "title": t.Title, "stale": stale, "updated_at": t.UpdatedAt.Format(time.RFC3339)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// apiSearchStats returns the search analytics report.
func (s *Server) apiSearchStats(w http.ResponseWriter, r *http.Request) {
	days := atoiDefault(r.URL.Query().Get("days"), 30)
	rep, err := s.Store.SearchReport(r.Context(), days)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// langLabel maps a language code to a display label.
func langLabel(lang string) string {
	switch strings.ToLower(lang) {
	case "en", "en-us", "en_us":
		return "English"
	case "zh", "zh-cn", "zh_cn", "":
		return "中文"
	default:
		return lang
	}
}

// normalizeLang folds language codes to zh/en buckets.
func normalizeLang(lang string) string {
	l := strings.ToLower(lang)
	if strings.HasPrefix(l, "en") {
		return "en"
	}
	return "zh"
}

// pathPrefix returns the URL prefix for a language ("" for the default).
func pathPrefix(lang string) string {
	if normalizeLang(lang) == "en" {
		return "/en"
	}
	return ""
}

// postURL builds the localized post URL.
func postURL(lang, slug string) string {
	return pathPrefix(lang) + "/posts/" + slug
}

func timePtr(t time.Time) *time.Time { return &t }
