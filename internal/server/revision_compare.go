package server

import (
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"
)

var errNotFoundRevision = fmt.Errorf("revision not found")

// wordSegment is a run of word-level diff text with an operation.
type wordSegment struct {
	Op   string `json:"op"` // same | add | del
	Text string `json:"text"`
}

// sideDiffLine is one row of the side-by-side diff view.
type sideDiffLine struct {
	Type        string        `json:"type"` // same | add | del | modified
	OldNo       int           `json:"old_no,omitempty"`
	NewNo       int           `json:"new_no,omitempty"`
	OldText     string        `json:"old_text,omitempty"`
	NewText     string        `json:"new_text,omitempty"`
	OldSegments []wordSegment `json:"old_segments,omitempty"`
	NewSegments []wordSegment `json:"new_segments,omitempty"`
}

// computeRevisionDiff builds line diff, side-by-side word diff and unified patch.
func computeRevisionDiff(oldText, newText, oldLabel, newLabel string) ([]diffLine, []sideDiffLine, string, int, int, int, int) {
	lines, added, removed := lineDiff(oldText, newText)
	side, wordAdded, wordRemoved := buildSideBySide(lines)
	unified := buildUnifiedDiff(oldLabel, newLabel, oldText, newText)
	return lines, side, unified, added, removed, wordAdded, wordRemoved
}

func buildSideBySide(lines []diffLine) ([]sideDiffLine, int, int) {
	var out []sideDiffLine
	wordAdded, wordRemoved := 0, 0
	for i := 0; i < len(lines); {
		if lines[i].Type == "same" {
			out = append(out, sideDiffLine{
				Type: "same", OldNo: lines[i].OldNo, NewNo: lines[i].NewNo,
				OldText: lines[i].Text, NewText: lines[i].Text,
			})
			i++
			continue
		}
		var dels, adds []diffLine
		for i < len(lines) && lines[i].Type != "same" {
			if lines[i].Type == "del" {
				dels = append(dels, lines[i])
			} else {
				adds = append(adds, lines[i])
			}
			i++
		}
		maxLen := len(dels)
		if len(adds) > maxLen {
			maxLen = len(adds)
		}
		for k := 0; k < maxLen; k++ {
			row := sideDiffLine{}
			switch {
			case k < len(dels) && k < len(adds):
				oldSegs, newSegs, wa, wr := wordDiffSegments(dels[k].Text, adds[k].Text)
				row = sideDiffLine{
					Type: "modified", OldNo: dels[k].OldNo, NewNo: adds[k].NewNo,
					OldText: dels[k].Text, NewText: adds[k].Text,
					OldSegments: oldSegs, NewSegments: newSegs,
				}
				wordAdded += wa
				wordRemoved += wr
			case k < len(dels):
				row = sideDiffLine{
					Type: "del", OldNo: dels[k].OldNo, OldText: dels[k].Text,
					OldSegments: []wordSegment{{Op: "del", Text: dels[k].Text}},
				}
				wordRemoved += len([]rune(dels[k].Text))
			default:
				row = sideDiffLine{
					Type: "add", NewNo: adds[k].NewNo, NewText: adds[k].Text,
					NewSegments: []wordSegment{{Op: "add", Text: adds[k].Text}},
				}
				wordAdded += len([]rune(adds[k].Text))
			}
			out = append(out, row)
		}
	}
	return out, wordAdded, wordRemoved
}

// revisionTokens splits text into diff tokens: ASCII words, whitespace runs,
// individual CJK characters, and individual punctuation marks.
func revisionTokens(s string) []string {
	var out []string
	var word, spaces []rune
	flushWord := func() {
		if len(word) > 0 {
			out = append(out, string(word))
			word = nil
		}
	}
	flushSpaces := func() {
		if len(spaces) > 0 {
			out = append(out, string(spaces))
			spaces = nil
		}
	}
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			flushWord()
			spaces = append(spaces, r)
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'):
			flushSpaces()
			word = append(word, r)
		case r >= 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			flushWord()
			flushSpaces()
			out = append(out, string(r))
		default:
			flushWord()
			flushSpaces()
			out = append(out, string(r))
		}
	}
	flushWord()
	flushSpaces()
	return out
}

func appendWordSeg(segs []wordSegment, op, text string) []wordSegment {
	if text == "" {
		return segs
	}
	if n := len(segs); n > 0 && segs[n-1].Op == op {
		segs[n-1].Text += text
		return segs
	}
	return append(segs, wordSegment{Op: op, Text: text})
}

// wordDiffSegments computes a token-level LCS diff between two lines.
func wordDiffSegments(oldText, newText string) (oldSegs, newSegs []wordSegment, added, removed int) {
	if oldText == newText {
		if oldText != "" {
			oldSegs = []wordSegment{{Op: "same", Text: oldText}}
			newSegs = []wordSegment{{Op: "same", Text: newText}}
		}
		return
	}
	a := revisionTokens(oldText)
	b := revisionTokens(newText)
	type op struct {
		kind string
		text string
	}
	var ops []op
	if len(a)*len(b) > 1000000 {
		pre := 0
		for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
			pre++
		}
		suf := 0
		for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
			suf++
		}
		for i := 0; i < pre; i++ {
			ops = append(ops, op{"same", a[i]})
		}
		for i := pre; i < len(a)-suf; i++ {
			ops = append(ops, op{"del", a[i]})
		}
		for j := pre; j < len(b)-suf; j++ {
			ops = append(ops, op{"add", b[j]})
		}
		for k := 0; k < suf; k++ {
			ops = append(ops, op{"same", a[len(a)-suf+k]})
		}
	} else {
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
		i, j := 0, 0
		for i < n && j < m {
			switch {
			case a[i] == b[j]:
				ops = append(ops, op{"same", a[i]})
				i++
				j++
			case lcs[i+1][j] >= lcs[i][j+1]:
				ops = append(ops, op{"del", a[i]})
				i++
			default:
				ops = append(ops, op{"add", b[j]})
				j++
			}
		}
		for ; i < n; i++ {
			ops = append(ops, op{"del", a[i]})
		}
		for ; j < m; j++ {
			ops = append(ops, op{"add", b[j]})
		}
	}
	for _, o := range ops {
		switch o.kind {
		case "same":
			oldSegs = appendWordSeg(oldSegs, "same", o.text)
			newSegs = appendWordSeg(newSegs, "same", o.text)
		case "del":
			oldSegs = appendWordSeg(oldSegs, "del", o.text)
			removed += len([]rune(o.text))
		case "add":
			newSegs = appendWordSeg(newSegs, "add", o.text)
			added += len([]rune(o.text))
		}
	}
	return
}

func cleanDiffLabel(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "\r", " "))
	if s == "" {
		return "untitled"
	}
	return s
}

// buildUnifiedDiff emits a valid whole-file unified diff hunk.
func buildUnifiedDiff(oldLabel, newLabel, oldText, newText string) string {
	lines, _, _ := lineDiff(oldText, newText)
	oldCount := len(splitDiffLines(oldText))
	newCount := len(splitDiffLines(newText))
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", cleanDiffLabel(oldLabel), cleanDiffLabel(newLabel))
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", map[bool]int{true: 0, false: 1}[oldCount == 0], oldCount, map[bool]int{true: 0, false: 1}[newCount == 0], newCount)
	for _, l := range lines {
		prefix := " "
		switch l.Type {
		case "add":
			prefix = "+"
		case "del":
			prefix = "-"
		}
		b.WriteString(prefix)
		b.WriteString(l.Text)
		b.WriteString("\n")
	}
	return b.String()
}

// apiRevisionCompare compares any two revisions (or "current") of a content item.
func (s *Server) apiRevisionCompare(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.ContentByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "没有查看修订历史的权限")
		return
	}
	type snapshot struct {
		id      string
		title   string
		raw     string
		version string
	}
	resolve := func(ref string) (snapshot, error) {
		if ref == "" || ref == "current" {
			return snapshot{id: "current", title: c.Title, raw: c.ContentRaw, version: fmt.Sprint(c.Version)}, nil
		}
		rev, err := s.Store.Revision(r.Context(), ref)
		if err != nil || rev.ContentID != c.ID {
			return snapshot{}, errNotFoundRevision
		}
		return snapshot{id: rev.ID, title: rev.Title, raw: rev.ContentRaw, version: fmt.Sprint(rev.Version)}, nil
	}
	fromRef := r.URL.Query().Get("from")
	toRef := r.URL.Query().Get("to")
	if fromRef == "" {
		fromRef = chi.URLParam(r, "rev")
	}
	if toRef == "" {
		toRef = "current"
	}
	from, ferr := resolve(fromRef)
	if ferr != nil {
		writeError(w, http.StatusNotFound, "not_found", "来源版本不存在")
		return
	}
	to, terr := resolve(toRef)
	if terr != nil {
		writeError(w, http.StatusNotFound, "not_found", "目标版本不存在")
		return
	}
	lines, side, unified, added, removed, wordAdded, wordRemoved := computeRevisionDiff(from.raw, to.raw, from.title, to.title)
	if r.URL.Query().Get("format") == "patch" {
		fname := fmt.Sprintf("kernpad-diff-v%s-to-%s.diff", from.version, to.version)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(unified))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from":            from.id,
		"to":              to.id,
		"from_version":    from.version,
		"to_version":      to.version,
		"revision":        from.id,
		"version":         from.version,
		"current_version": c.Version,
		"old_title":       from.title,
		"new_title":       to.title,
		"title_changed":   from.title != to.title,
		"lines":           lines,
		"side_by_side":    side,
		"unified":         unified,
		"added":           added,
		"removed":         removed,
		"word_added":      wordAdded,
		"word_removed":    wordRemoved,
	})
}
