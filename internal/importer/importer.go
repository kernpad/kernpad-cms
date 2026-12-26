// Package importer parses third-party export files into Kernpad drafts.
package importer

import (
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// Draft is a normalized content item produced by an import.
type Draft struct {
	Title      string
	Slug       string
	ContentRaw string
	Excerpt    string
	Type       string
	Status     string
	CreatedAt  time.Time
	ExternalID string
}

// Import parses format ("wxr" or "csv") from r.
func Import(format string, r io.Reader) ([]Draft, error) {
	switch strings.ToLower(format) {
	case "wxr", "wordpress":
		return parseWXR(r)
	case "csv":
		return parseCSV(r)
	}
	return nil, fmt.Errorf("不支持的导入格式：%s", format)
}

type wxrRSS struct {
	Channel struct {
		Items []wxrItem `xml:"item"`
	} `xml:"channel"`
}

type wxrItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	PubDate     string `xml:"pubDate"`
	Creator     string `xml:"creator"`
	Description string `xml:"description"`
	Content     string `xml:"encoded"`
	PostID      string `xml:"post_id"`
	PostName    string `xml:"post_name"`
	PostType    string `xml:"post_type"`
	Status      string `xml:"status"`
	Excerpt     string `xml:"post_excerpt"`
}

func parseWXR(r io.Reader) ([]Draft, error) {
	var doc wxrRSS
	dec := xml.NewDecoder(r)
	dec.CharsetReader = charsetReader
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("解析 WXR 失败：%w", err)
	}
	out := []Draft{}
	for _, it := range doc.Channel.Items {
		typ := strings.ToLower(strings.TrimSpace(it.PostType))
		if typ != "post" && typ != "page" {
			continue
		}
		title := strings.TrimSpace(htmlUnescape(it.Title))
		if title == "" {
			continue
		}
		status := "draft"
		if typ == "page" {
			status = "draft"
		}
		d := Draft{
			Title:      title,
			Slug:       strings.TrimSpace(it.PostName),
			ContentRaw: HTMLToMarkdown(it.Content),
			Excerpt:    strings.TrimSpace(htmlUnescape(it.Excerpt)),
			Type:       typ,
			Status:     status,
			ExternalID: strings.TrimSpace(it.PostID),
		}
		if d.Excerpt == "" {
			d.Excerpt = firstParagraph(d.ContentRaw)
		}
		if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(it.PubDate)); err == nil {
			d.CreatedAt = t
		}
		out = append(out, d)
	}
	return out, nil
}

func parseCSV(r io.Reader) ([]Draft, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析 CSV 失败：%w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("CSV 为空")
	}
	head := map[string]int{}
	for i, h := range rows[0] {
		head[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(row []string, key string) string {
		i, ok := head[key]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	out := []Draft{}
	for _, row := range rows[1:] {
		title := get(row, "title")
		if title == "" {
			continue
		}
		typ := strings.ToLower(get(row, "type"))
		if typ != "page" {
			typ = "post"
		}
		d := Draft{
			Title:      title,
			Slug:       get(row, "slug"),
			ContentRaw: strings.ReplaceAll(get(row, "content"), `\n`, "\n"),
			Excerpt:    get(row, "excerpt"),
			Type:       typ,
			Status:     "draft",
		}
		if t, err := time.Parse(time.RFC3339, get(row, "published_at")); err == nil {
			d.CreatedAt = t
		}
		out = append(out, d)
	}
	return out, nil
}

func firstParagraph(md string) string {
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ">") {
			continue
		}
		if len([]rune(line)) > 120 {
			line = string([]rune(line)[:120]) + "…"
		}
		return line
	}
	return ""
}

var (
	reScript = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	rePre    = regexp.MustCompile(`(?is)<pre[^>]*>(.*?)</pre>`)
	reBR     = regexp.MustCompile(`(?i)<br\s*/?>`)
	reH      = regexp.MustCompile(`(?is)<h([1-6])[^>]*>(.*?)</h[1-6]>`)
	reLI     = regexp.MustCompile(`(?is)<li[^>]*>(.*?)</li>`)
	reP      = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	reQuote  = regexp.MustCompile(`(?is)<blockquote[^>]*>(.*?)</blockquote>`)
	reStrong = regexp.MustCompile(`(?is)<(strong|b)[^>]*>(.*?)</(strong|b)>`)
	reEm     = regexp.MustCompile(`(?is)<(em|i)[^>]*>(.*?)</(em|i)>`)
	reA      = regexp.MustCompile(`(?is)<a[^>]*href="([^"]*)"[^>]*>(.*?)</a>`)
	reImg    = regexp.MustCompile(`(?is)<img[^>]*src="([^"]*)"[^>]*alt="([^"]*)"[^>]*>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]+>`)
)

// HTMLToMarkdown converts the common WordPress HTML subset into Markdown.
// Unknown tags are stripped; this is intentionally lossy but keeps the text.
func HTMLToMarkdown(src string) string {
	s := reScript.ReplaceAllString(src, "")
	s = rePre.ReplaceAllStringFunc(s, func(m string) string {
		inner := rePre.FindStringSubmatch(m)[1]
		inner = reTag.ReplaceAllString(inner, "")
		return "\n```\n" + htmlUnescape(strings.TrimSpace(inner)) + "\n```\n"
	})
	s = reBR.ReplaceAllString(s, "\n")
	s = reH.ReplaceAllString(s, "\n\n$1$2$1\n\n")
	s = reQuote.ReplaceAllString(s, "\n\n> $1\n\n")
	s = reLI.ReplaceAllString(s, "\n- $1")
	s = reP.ReplaceAllString(s, "\n\n$1\n\n")
	s = reStrong.ReplaceAllString(s, "**$2**")
	s = reEm.ReplaceAllString(s, "*$2*")
	s = reA.ReplaceAllString(s, "[$2]($1)")
	s = reImg.ReplaceAllString(s, "![$2]($1)")
	s = reTag.ReplaceAllString(s, "")
	s = htmlUnescape(s)
	s = regexp.MustCompile(`[ \t]+\n`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`\n{3,}`).ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func htmlUnescape(s string) string {
	r := strings.NewReplacer(
		"&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&#8217;", "’", "&#8216;", "‘", "&#8220;", "“", "&#8221;", "”", "&nbsp;", " ",
	)
	return r.Replace(s)
}

func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "", "utf-8", "utf8":
		return input, nil
	}
	return nil, fmt.Errorf("不支持的字符集：%s（请先转成 UTF-8）", charset)
}
