package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
)

type mergeHunk struct {
	Start int
	End   int
	Lines []string
}

type taggedHunk struct {
	Side string // ours | theirs
	mergeHunk
}

type mergeConflict struct {
	BaseStart int      `json:"base_start"`
	BaseEnd   int      `json:"base_end"`
	Ours      []string `json:"ours"`
	Theirs    []string `json:"theirs"`
}

func splitMergeLines(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

// sideHunks computes line replacement hunks for side relative to base using a
// longest-common-subsequence alignment. Very large inputs fall back to a single
// whole-document replacement.
func sideHunks(base, side []string) []mergeHunk {
	n, m := len(base), len(side)
	var pairs [][2]int
	if n*m > 4_000_000 {
		if n == 0 && m == 0 {
			return nil
		}
		return []mergeHunk{{Start: 0, End: n, Lines: append([]string{}, side...)}}
	}
	if n > 0 && m > 0 {
		dp := make([][]int, n+1)
		for i := range dp {
			dp[i] = make([]int, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if base[i] == side[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			switch {
			case base[i] == side[j]:
				pairs = append(pairs, [2]int{i, j})
				i++
				j++
			case dp[i+1][j] >= dp[i][j+1]:
				i++
			default:
				j++
			}
		}
	}
	prevB, prevS := -1, -1
	var out []mergeHunk
	flush := func(b, s int) {
		start, end := prevB+1, b
		repl := append([]string{}, side[prevS+1:s]...)
		if start == end && len(repl) == 0 {
			return
		}
		out = append(out, mergeHunk{Start: start, End: end, Lines: repl})
	}
	for _, p := range pairs {
		flush(p[0], p[1])
		prevB, prevS = p[0], p[1]
	}
	flush(n, m)
	return out
}

// merge3Way merges two line-based variants against a common base. Non
// overlapping edits are applied automatically; overlapping edits become
// conflict markers in the merged document. It also reports whether any
// conflict was found and the conflict details.
func merge3Way(base, ours, theirs string) (merged string, conflicts []mergeConflict, auto bool) {
	baseL := splitMergeLines(base)
	oursL := splitMergeLines(ours)
	theirsL := splitMergeLines(theirs)
	if ours == theirs {
		return ours, []mergeConflict{}, true
	}
	var all []taggedHunk
	for _, h := range sideHunks(baseL, oursL) {
		all = append(all, taggedHunk{Side: "ours", mergeHunk: h})
	}
	for _, h := range sideHunks(baseL, theirsL) {
		all = append(all, taggedHunk{Side: "theirs", mergeHunk: h})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Start != all[j].Start {
			return all[i].Start < all[j].Start
		}
		if all[i].End != all[j].End {
			return all[i].End < all[j].End
		}
		return all[i].Side < all[j].Side
	})
	conflicts = []mergeConflict{}
	var out []string
	pos := 0
	for idx := 0; idx < len(all); {
		groupStart := all[idx].Start
		if groupStart < pos {
			groupStart = pos
		}
		if groupStart > len(baseL) {
			groupStart = len(baseL)
		}
		out = append(out, baseL[pos:groupStart]...)
		groupEnd := all[idx].End
		group := []taggedHunk{all[idx]}
		idx++
		for idx < len(all) {
			h := all[idx]
			if h.Start < groupEnd || h.Start == groupStart {
				if h.End > groupEnd {
					groupEnd = h.End
				}
				group = append(group, h)
				idx++
				continue
			}
			break
		}
		if groupEnd < groupStart {
			groupEnd = groupStart
		}
		var oursLines, theirsLines []string
		hasOurs, hasTheirs := false, false
		for _, h := range group {
			if h.Side == "ours" {
				hasOurs = true
				oursLines = append(oursLines, h.Lines...)
			} else {
				hasTheirs = true
				theirsLines = append(theirsLines, h.Lines...)
			}
		}
		switch {
		case hasOurs && !hasTheirs:
			out = append(out, oursLines...)
		case hasTheirs && !hasOurs:
			out = append(out, theirsLines...)
		case stringSlicesEqual(oursLines, theirsLines):
			out = append(out, oursLines...)
		default:
			conflicts = append(conflicts, mergeConflict{BaseStart: groupStart, BaseEnd: groupEnd, Ours: oursLines, Theirs: theirsLines})
			out = append(out, "<<<<<<< ours")
			out = append(out, oursLines...)
			out = append(out, "=======")
			out = append(out, theirsLines...)
			out = append(out, ">>>>>>> theirs")
		}
		pos = groupEnd
	}
	if pos < len(baseL) {
		out = append(out, baseL[pos:]...)
	}
	merged = strings.Join(out, "\n")
	return merged, conflicts, len(conflicts) == 0
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type resolvedRevision struct {
	ID      string
	Title   string
	Raw     string
	Version string
}

func (s *Server) resolveRevisionRef(r *http.Request, contentID, ref string) (resolvedRevision, error) {
	if ref == "" || ref == "current" {
		c, err := s.Store.ContentByID(r.Context(), contentID)
		if err != nil || c == nil {
			return resolvedRevision{}, fmt.Errorf("content not found")
		}
		return resolvedRevision{ID: "current", Title: c.Title, Raw: c.ContentRaw, Version: fmt.Sprint(c.Version)}, nil
	}
	rev, err := s.Store.Revision(r.Context(), ref)
	if err != nil || rev == nil || rev.ContentID != contentID {
		return resolvedRevision{}, errNotFoundRevision
	}
	return resolvedRevision{ID: rev.ID, Title: rev.Title, Raw: rev.ContentRaw, Version: fmt.Sprint(rev.Version)}, nil
}

// apiRevisionMerge performs a 3-way line merge of two revision branches
// against a common base revision (or "current"). Conflicts are returned with
// markers in merged for the editor to resolve manually.
func (s *Server) apiRevisionMerge(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, err := s.Store.ContentByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "没有编辑该内容的权限")
		return
	}
	var req struct {
		Base   string `json:"base"`
		Ours   string `json:"ours"`
		Theirs string `json:"theirs"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求内容不合法")
		return
	}
	if strings.TrimSpace(req.Base) == "" || strings.TrimSpace(req.Theirs) == "" {
		writeError(w, http.StatusBadRequest, "missing_refs", "base 与 theirs 修订引用不能为空")
		return
	}
	if req.Ours == "" {
		req.Ours = "current"
	}
	base, berr := s.resolveRevisionRef(r, id, req.Base)
	if berr != nil {
		writeError(w, http.StatusNotFound, "base_not_found", "基准版本不存在")
		return
	}
	ours, oerr := s.resolveRevisionRef(r, id, req.Ours)
	if oerr != nil {
		writeError(w, http.StatusNotFound, "ours_not_found", "当前分支版本不存在")
		return
	}
	theirs, terr := s.resolveRevisionRef(r, id, req.Theirs)
	if terr != nil {
		writeError(w, http.StatusNotFound, "theirs_not_found", "目标分支版本不存在")
		return
	}
	merged, conflicts, auto := merge3Way(base.Raw, ours.Raw, theirs.Raw)
	writeJSON(w, http.StatusOK, map[string]any{
		"base":         base.ID,
		"ours":         ours.ID,
		"theirs":       theirs.ID,
		"base_title":   base.Title,
		"ours_title":   ours.Title,
		"theirs_title": theirs.Title,
		"merged":       merged,
		"conflicts":    conflicts,
		"auto":         auto,
	})
}
