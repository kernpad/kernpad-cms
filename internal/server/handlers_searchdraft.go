package server

import (
	"net/http"

	"kernpad/internal/model"
)

// apiSearchDraft creates a draft post from a search query (no-result words).
func (s *Server) apiSearchDraft(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var in struct {
		Query string `json:"query"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if q := trimSpace(in.Query); q == "" {
		writeError(w, http.StatusBadRequest, "query_required", "搜索词不能为空")
		return
	}
	title := in.Query
	c := &model.Content{
		Type:       "post",
		Title:      title,
		Slug:       slugifyName(title),
		Status:     model.ContentDraft,
		AuthorID:   u.ID,
		ContentRaw: "## " + title + "\n\n（来自搜索词：「" + title + "」，先把读者想找的答案写出来。）\n",
		Lang:       "zh-CN",
	}
	if err := s.Store.CreateContent(r.Context(), c); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "content.create", c.Type, c.ID, "搜索词建草稿："+title)
	writeJSON(w, http.StatusCreated, map[string]any{"id": c.ID, "slug": c.Slug})
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\n' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 {
		c := s[len(s)-1]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			break
		}
		s = s[:len(s)-1]
	}
	return s
}
