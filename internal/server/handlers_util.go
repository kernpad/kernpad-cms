package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/markdown"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func markdownRender(s string) string   { return markdown.Render(s) }
func markdownSanitize(s string) string { return markdown.Sanitize(s) }

var slugAliases = map[string]string{
	"产品": "product", "教程": "guides", "关于": "about", "联系": "contact",
	"开始": "start", "文档": "docs", "更新": "changelog",
}

// slugifyName converts a title into a URL slug. ASCII is lowercased with
// dashes; CJK is preserved (the spec allows UTF-8 slugs) unless an alias fits.
func slugifyName(name string) string {
	name = strings.TrimSpace(name)
	if v, ok := slugAliases[name]; ok {
		return v
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == ' ' || r == '-' || r == '_' || r == '/' || r == '.':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			b.WriteRune(r)
			dash = false
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "item-" + randomHex(3)
	}
	if len([]rune(out)) > 80 {
		out = string([]rune(out)[:80])
	}
	return out
}

// themeSummaries lists installed themes for the admin UI and login branding.
func (s *Server) themeSummaries(active string) []map[string]any {
	if s.Themes == nil {
		return nil
	}
	out := make([]map[string]any, 0, 4)
	for _, t := range s.Themes.All() {
		out = append(out, map[string]any{
			"id": t.ID, "name": t.Name, "version": t.Version, "author": t.Author,
			"description": t.Description, "screenshot": t.ScreenshotURL(),
			"active": t.ID == active, "source": t.Source,
			"settings": t.Settings,
		})
	}
	return out
}

func (s *Server) activeThemeID(ctx context.Context) string {
	return s.Store.Settings(ctx)["appearance.theme"]
}

// canViewDrafts reports whether the current user may read unpublished content.
func canViewDrafts(u *model.User) bool {
	return u != nil && auth.Can(u.Role, auth.PermContentDraft)
}

// storeErr maps store errors to API responses.
func storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "内容不存在或已被删除")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "内容已被其他人修改，请刷新后重试")
	case errors.Is(err, store.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "没有权限执行该操作")
	default:
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	s := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0") + " " + []string{"KB", "MB", "GB", "TB"}[exp]
}

// writeFileAtomic replaces a file in one rename so a crash cannot corrupt it.
func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func ensureDir(p string) error { return os.MkdirAll(filepath.Clean(p), 0o755) }

// menuLink is the JSON shape stored for navigation menus.
type menuLink struct {
	Label  string `json:"label"`
	URL    string `json:"url"`
	Key    string `json:"key,omitempty"`
	Active bool   `json:"active,omitempty"`
}

// decodeLinks parses a JSON encoded menu list, tolerating empty/garbage input.
func decodeLinks(raw string) []menuLink {
	if strings.TrimSpace(raw) == "" {
		return []menuLink{}
	}
	var out []menuLink
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []menuLink{}
	}
	for i := range out {
		if out[i].Key == "" {
			out[i].Key = out[i].URL
		}
	}
	return out
}
func routeParam(r *http.Request, key string) string { return chi.URLParam(r, key) }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
