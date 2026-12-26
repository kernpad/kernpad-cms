package server

import (
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"
)

type themeI18nLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
	CJK  int    `json:"cjk"`
}

type themeI18nFile struct {
	Path  string          `json:"path"`
	Count int             `json:"count"`
	Lines []themeI18nLine `json:"lines"`
}

type themeI18nReport struct {
	Theme         string          `json:"theme"`
	CheckedFiles  int             `json:"checked_files"`
	TotalCJK      int             `json:"total_cjk"`
	Hardcoded     bool            `json:"hardcoded"`
	Files         []themeI18nFile `json:"files"`
	HeuristicNote string          `json:"heuristic_note"`
}

var (
	i18nTplActionRe = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	i18nCommentRe   = regexp.MustCompile(`(?s)<!--.*?-->`)
	i18nBlockRe     = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	i18nTagRe       = regexp.MustCompile(`(?s)<[^>]*>`)
)

func countCJK(s string) int {
	n := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			n++
		}
	}
	return n
}

// analyzeThemeTemplateText strips Go template actions, HTML comments, script
// and style blocks, then counts Han characters left in visible text. It is a
// heuristic audit helper: Chinese text in comments/JS strings can be flagged
// and some intentionally embedded brand copy may need review.
func analyzeThemeTemplateText(rel, content string) themeI18nFile {
	f := themeI18nFile{Path: rel, Lines: []themeI18nLine{}}
	cleaned := i18nTplActionRe.ReplaceAllString(content, "")
	cleaned = i18nCommentRe.ReplaceAllString(cleaned, "")
	cleaned = i18nBlockRe.ReplaceAllString(cleaned, "")
	cleaned = i18nTagRe.ReplaceAllString(cleaned, " ")
	origLines := strings.Split(content, "\n")
	cleanLines := strings.Split(cleaned, "\n")
	for i, line := range cleanLines {
		n := countCJK(line)
		if n == 0 {
			continue
		}
		text := strings.Join(strings.Fields(line), " ")
		if len([]rune(text)) > 120 {
			text = string([]rune(text)[:120]) + "…"
		}
		orig := ""
		if i < len(origLines) {
			orig = strings.TrimSpace(origLines[i])
			if len([]rune(orig)) > 120 {
				orig = string([]rune(orig)[:120]) + "…"
			}
		}
		if orig != "" && orig != text {
			text = orig
		}
		f.Lines = append(f.Lines, themeI18nLine{Line: i + 1, Text: text, CJK: n})
		f.Count += n
	}
	return f
}

func (s *Server) apiThemeI18nCheck(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if id == "" || strings.ContainsAny(id, `/\`) {
		writeError(w, http.StatusBadRequest, "bad_id", "主题 ID 不正确")
		return
	}
	if _, ok := s.Themes.Versions()[id]; !ok {
		writeError(w, http.StatusNotFound, "not_found", "主题不存在")
		return
	}
	files, err := s.Themes.Files(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "files_failed", err.Error())
		return
	}
	report := themeI18nReport{
		Theme:         id,
		Files:         []themeI18nFile{},
		HeuristicNote: "启发式检查：统计去掉模板表达式、注释、脚本/样式和标签后可见文本中的中文字符，结果仅供排查硬编码文案参考。",
	}
	for _, f := range files {
		lower := strings.ToLower(f.Path)
		if !(strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")) {
			continue
		}
		report.CheckedFiles++
		raw, err := s.Themes.ReadFile(id, f.Path)
		if err != nil {
			continue
		}
		res := analyzeThemeTemplateText(f.Path, string(raw))
		if res.Count > 0 {
			report.TotalCJK += res.Count
			report.Files = append(report.Files, res)
		}
	}
	report.Hardcoded = report.TotalCJK > 0
	writeJSON(w, http.StatusOK, report)
}
