package server

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

var segmentSplit = regexp.MustCompile(`\n\s*\n`)

// splitSegments turns markdown into blank-line separated blocks.
func splitSegments(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	parts := segmentSplit.Split(strings.TrimSpace(raw), -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

type segmentPair struct {
	Index  int    `json:"index"`
	Source string `json:"source"`
	Target string `json:"target"`
	Same   bool   `json:"same"`
}

// apiContentSegments pairs a translation with its source paragraph by paragraph.
func (s *Server) apiContentSegments(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !auth.Can(u.Role, auth.PermContentUpdateAny) && c.AuthorID != u.ID {
		writeError(w, http.StatusForbidden, "forbidden", "无权查看这条内容")
		return
	}
	if c.GroupID == "" || c.Lang == "" {
		writeError(w, http.StatusBadRequest, "not_translation", "这条内容还没有语言分组")
		return
	}
	src, err := s.Store.SourceForGroup(r.Context(), c.GroupID, c.Lang)
	if err != nil {
		writeError(w, http.StatusNotFound, "no_source", "找不到原文")
		return
	}
	sParts := splitSegments(src.ContentRaw)
	tParts := splitSegments(c.ContentRaw)
	n := len(sParts)
	if len(tParts) > n {
		n = len(tParts)
	}
	pairs := make([]segmentPair, 0, n)
	for i := 0; i < n; i++ {
		var a, b string
		if i < len(sParts) {
			a = sParts[i]
		}
		if i < len(tParts) {
			b = tParts[i]
		}
		pairs = append(pairs, segmentPair{Index: i, Source: a, Target: b, Same: a == b})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          c.ID,
		"lang":        c.Lang,
		"source_lang": src.Lang,
		"source_id":   src.ID,
		"pairs":       pairs,
	})
}

// apiContentSegmentsSync copies the selected paragraphs from source into target.
func (s *Server) apiContentSegmentsSync(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Indexes []int `json:"indexes"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	u := userFrom(r)
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !auth.Can(u.Role, auth.PermContentUpdateAny) && c.AuthorID != u.ID {
		writeError(w, http.StatusForbidden, "forbidden", "无权修改这条内容")
		return
	}
	if c.GroupID == "" || c.Lang == "" {
		writeError(w, http.StatusBadRequest, "not_translation", "这条内容还没有语言分组")
		return
	}
	src, err := s.Store.SourceForGroup(r.Context(), c.GroupID, c.Lang)
	if err != nil {
		writeError(w, http.StatusNotFound, "no_source", "找不到原文")
		return
	}
	sParts := splitSegments(src.ContentRaw)
	tParts := splitSegments(c.ContentRaw)
	changed := 0
	for _, idx := range in.Indexes {
		if idx < 0 || idx >= len(sParts) {
			continue
		}
		if idx < len(tParts) {
			if tParts[idx] != sParts[idx] {
				tParts[idx] = sParts[idx]
				changed++
			}
			continue
		}
		for len(tParts) < idx {
			tParts = append(tParts, "")
		}
		tParts = append(tParts, sParts[idx])
		changed++
	}
	if changed == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "changed": 0, "version": c.Version})
		return
	}
	c.ContentRaw = strings.Join(tParts, "\n\n")
	if err := s.Store.UpdateContent(r.Context(), c, c.Version, "段落同步："+strconv.Itoa(changed)+" 段"); err != nil {
		storeErr(w, err)
		return
	}
	ver := c.Version
	if updated, err := s.Store.ContentByID(r.Context(), c.ID); err == nil && updated != nil {
		ver = updated.Version
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "changed": changed, "version": ver})
}
