// Package widgets renders small configurable blocks for theme slots.
package widgets

import (
	"context"
	"encoding/json"
	"html/template"
	"strings"

	"kernpad/internal/store"
)

// Widget is one configured block.
type Widget struct {
	Type  string   `json:"type"` // text | links | recent | tags
	Title string   `json:"title"`
	Text  string   `json:"text,omitempty"`
	Links []Link   `json:"links,omitempty"`
	Limit int      `json:"limit,omitempty"`
	Items []string `json:"items,omitempty"`
}

// Link is a labeled URL inside a links widget.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Parse decodes a widgets.* JSON setting.
func Parse(raw string) []Widget {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var ws []Widget
	if err := json.Unmarshal([]byte(raw), &ws); err != nil {
		return nil
	}
	out := make([]Widget, 0, len(ws))
	for _, w := range ws {
		if len(out) >= 8 {
			break
		}
		w.Title = strings.TrimSpace(w.Title)
		w.Text = strings.TrimSpace(w.Text)
		switch w.Type {
		case "text", "links", "recent", "tags":
			out = append(out, w)
		}
	}
	return out
}

// Render turns widgets into escaped HTML for a theme slot.
func Render(ctx context.Context, st *store.Store, list []Widget) template.HTML {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	for _, w := range list {
		b.WriteString(`<section class="widget"><h3 class="widget-title">` + template.HTMLEscapeString(w.Title) + `</h3>`)
		switch w.Type {
		case "text":
			paras := strings.Split(w.Text, "\n\n")
			for _, p := range paras {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				b.WriteString(`<p>` + strings.ReplaceAll(template.HTMLEscapeString(p), "\n", "<br>") + `</p>`)
			}
		case "links":
			b.WriteString(`<ul class="widget-links">`)
			for _, l := range w.Links {
				if l.Label == "" || l.URL == "" {
					continue
				}
				b.WriteString(`<li><a href="` + template.HTMLEscapeString(l.URL) + `">` + template.HTMLEscapeString(l.Label) + `</a></li>`)
			}
			b.WriteString(`</ul>`)
		case "recent":
			limit := w.Limit
			if limit <= 0 || limit > 10 {
				limit = 5
			}
			posts, _, err := st.ListContent(ctx, store.ContentFilter{Type: "post", Status: "published", Page: 1, Size: limit, Sort: "published"})
			if err == nil && len(posts) > 0 {
				b.WriteString(`<ul class="widget-links">`)
				for _, p := range posts {
					b.WriteString(`<li><a href="` + template.HTMLEscapeString(p.URL()) + `">` + template.HTMLEscapeString(p.Title) + `</a></li>`)
				}
				b.WriteString(`</ul>`)
			}
		case "tags":
			tags, err := st.ListTaxonomy(ctx, "tag", false)
			if err == nil && len(tags) > 0 {
				b.WriteString(`<div class="widget-tags">`)
				for i, t := range tags {
					if i >= 20 {
						break
					}
					b.WriteString(`<a class="widget-tag" href="/tags/` + template.HTMLEscapeString(t.Slug) + `">#` + template.HTMLEscapeString(t.Name) + `</a>`)
				}
				b.WriteString(`</div>`)
			}
		}
		b.WriteString(`</section>`)
	}
	return template.HTML(b.String())
}
