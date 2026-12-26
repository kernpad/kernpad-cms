// Package markdown converts Markdown to sanitized HTML.
package markdown

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Table, extension.Strikethrough, extension.TaskList, extension.Footnote),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

var policy = buildPolicy()

func buildPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[a-zA-Z0-9#+._-]+$`)).OnElements("code", "pre")
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("loading", "decoding").Matching(regexp.MustCompile(`^(lazy|eager|async|sync)$`)).OnElements("img")
	p.AllowAttrs("controls", "playsinline", "poster", "preload").OnElements("video")
	p.AllowAttrs("src", "type").OnElements("source")
	p.AllowAttrs("frameborder", "allowfullscreen", "allow").OnElements("iframe")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.RequireNoFollowOnLinks(false)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.RequireNoReferrerOnFullyQualifiedLinks(true)
	p.AllowAttrs("class").OnElements("sup")
	p.AllowAttrs("class", "id", "role").OnElements("section", "div")
	p.AllowAttrs("href").OnElements("a")
	p.AllowDataURIImages()
	return p
}

// Render converts Markdown source to sanitized HTML.
func Render(source string) string {
	var buf bytes.Buffer
	if err := md.Convert([]byte(source), &buf); err != nil {
		return "<p>" + escape(source) + "</p>"
	}
	out := policy.SanitizeBytes(buf.Bytes())
	return string(out)
}

// Plain strips Markdown/HTML markup and returns readable text.
func Plain(source string) string {
	html := Render(source)
	text := stripTags(html)
	return strings.Join(strings.Fields(text), " ")
}

var (
	reTag  = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpac = regexp.MustCompile(`[ \t\r\n]+`)
)

func stripTags(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&#39;", "'")
	return reSpac.ReplaceAllString(s, " ")
}

// Excerpt returns the first n runes of plain text.
func Excerpt(source string, n int) string {
	text := Plain(source)
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return string(r[:n]) + "…"
}

func escape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

// Sanitize applies the same policy to already-rendered HTML, e.g. plugin
// filter output, so plugin fragments can never inject scripts.
func Sanitize(html string) string {
	return policy.Sanitize(html)
}
