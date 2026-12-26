package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

type diffLine struct {
	Type  string `json:"type"` // same | add | del
	Text  string `json:"text"`
	OldNo int    `json:"old_no,omitempty"`
	NewNo int    `json:"new_no,omitempty"`
}

func splitDiffLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// lineDiff computes an LCS line diff (bounded for very large documents).
func lineDiff(oldText, newText string) ([]diffLine, int, int) {
	a := splitDiffLines(oldText)
	b := splitDiffLines(newText)
	if len(a) > 800 || len(b) > 800 {
		// Prefix/suffix trim keeps huge documents cheap.
		pre := 0
		for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
			pre++
		}
		suf := 0
		for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
			suf++
		}
		out := make([]diffLine, 0, len(a)+len(b))
		for i := 0; i < pre; i++ {
			out = append(out, diffLine{Type: "same", Text: a[i], OldNo: i + 1, NewNo: i + 1})
		}
		del, add := 0, 0
		for i := pre; i < len(a)-suf; i++ {
			out = append(out, diffLine{Type: "del", Text: a[i], OldNo: i + 1})
			del++
		}
		for i := pre; i < len(b)-suf; i++ {
			out = append(out, diffLine{Type: "add", Text: b[i], NewNo: i + 1})
			add++
		}
		for k := 0; k < suf; k++ {
			i, j := len(a)-suf+k, len(b)-suf+k
			out = append(out, diffLine{Type: "same", Text: a[i], OldNo: i + 1, NewNo: j + 1})
		}
		return out, add, del
	}
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var out []diffLine
	added, removed := 0, 0
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, diffLine{Type: "same", Text: a[i], OldNo: i + 1, NewNo: j + 1})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, diffLine{Type: "del", Text: a[i], OldNo: i + 1})
			removed++
			i++
		default:
			out = append(out, diffLine{Type: "add", Text: b[j], NewNo: j + 1})
			added++
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, diffLine{Type: "del", Text: a[i], OldNo: i + 1})
		removed++
	}
	for ; j < m; j++ {
		out = append(out, diffLine{Type: "add", Text: b[j], NewNo: j + 1})
		added++
	}
	return out, added, removed
}

func (s *Server) apiRevisionDiff(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "没有查看修订历史的权限")
		return
	}
	rev, err := s.Store.Revision(r.Context(), chi.URLParam(r, "rev"))
	if err != nil || rev.ContentID != c.ID {
		writeError(w, http.StatusNotFound, "not_found", "版本不存在")
		return
	}
	lines, side, unified, added, removed, wordAdded, wordRemoved := computeRevisionDiff(rev.ContentRaw, c.ContentRaw, rev.Title, c.Title)
	writeJSON(w, http.StatusOK, map[string]any{
		"revision":        rev.ID,
		"version":         rev.Version,
		"current_version": c.Version,
		"old_title":       rev.Title,
		"new_title":       c.Title,
		"title_changed":   rev.Title != c.Title,
		"lines":           lines,
		"side_by_side":    side,
		"unified":         unified,
		"added":           added,
		"removed":         removed,
		"word_added":      wordAdded,
		"word_removed":    wordRemoved,
	})
}
