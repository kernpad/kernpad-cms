// Package render - landing page templates.
//
// A landing page is a normal `page` content item whose `template` column names
// one of the built-in landing layouts (portfolio, product, docs, events,
// profile). Landings bypass the theme entirely: they are standalone documents
// with their own markup and styling, shipped inside the binary.
package render

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"

	"kernpad/internal/model"
)

// LandingPage is the data handed to a landing template.
type LandingPage struct {
	ID          string
	Site        Site
	Content     *model.Content
	Body        template.HTML
	Title       string
	Description string
	Canonical   string
	OGImage     string
	Now         time.Time
	Version     string
	Year        int
}

// LandingSet holds every landing template parsed at startup.
type LandingSet struct {
	sets  map[string]*template.Template
	order []string
}

// LandingTemplate describes one template for the admin picker.
type LandingTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

var landingMeta = map[string]LandingTemplate{
	"portfolio": {ID: "portfolio", Name: "作品集", Description: "深色画廊式布局，适合设计师、摄影师与独立开发者的作品展示。"},
	"product":   {ID: "product", Name: "产品页", Description: "明亮渐变首屏 + 特性区，适合 SaaS、工具或硬件产品的独立推广页。"},
	"docs":      {ID: "docs", Name: "文档页", Description: "左侧目录 + 正文窄栏，适合手册、规范、API 文档与长文阅读。"},
	"events":    {ID: "events", Name: "活动页", Description: "海报式大字号排版，突出时间、地点与报名按钮，适合发布会与线下活动。"},
	"profile":   {ID: "profile", Name: "个人主页", Description: "极简名片式布局，集中展示头像、简介与社交链接。"},
}

// LoadLanding parses every *.html file under dir of fsys into its own template.
func LoadLanding(fsys fs.FS) (*LandingSet, error) {
	set := &LandingSet{sets: map[string]*template.Template{}}
	if fsys == nil {
		return set, nil
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return set, nil
	}
	funcs := template.FuncMap{
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
		"initial": func(s string) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) == 0 {
				return "?"
			}
			return string(r[0])
		},
		"date": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.Format("2006-01-02")
		},
		"year": func() int { return time.Now().Year() },
		"field": func(body, key string) string {
			for _, line := range strings.Split(body, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, key) {
					v := strings.TrimLeft(strings.TrimSpace(strings.TrimPrefix(line, key)), ":：-— ")
					return strings.TrimSpace(v)
				}
			}
			return ""
		},
		"excerpt": func(s string, n int) string {
			r := []rune(strings.TrimSpace(s))
			if n > 0 && len(r) > n {
				return string(r[:n]) + "…"
			}
			return string(r)
		},
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".html")
		b, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, fmt.Errorf("landing %s: %w", id, err)
		}
		t, err := template.New(id).Funcs(funcs).Parse(string(b))
		if err != nil {
			return nil, fmt.Errorf("landing %s: %w", id, err)
		}
		set.sets[id] = t
		set.order = append(set.order, id)
	}
	sort.Strings(set.order)
	return set, nil
}

// Has reports whether id names a known landing template.
func (s *LandingSet) Has(id string) bool {
	if s == nil {
		return false
	}
	_, ok := s.sets[id]
	return ok
}

// Templates returns the picker entries for every installed landing template.
func (s *LandingSet) Templates() []LandingTemplate {
	if s == nil {
		return nil
	}
	out := make([]LandingTemplate, 0, len(s.order))
	for _, id := range s.order {
		if meta, ok := landingMeta[id]; ok {
			out = append(out, meta)
			continue
		}
		out = append(out, LandingTemplate{ID: id, Name: id, Description: ""})
	}
	return out
}

// Name returns a human name for a landing template id.
func (s *LandingSet) Name(id string) string {
	if meta, ok := landingMeta[id]; ok {
		return meta.Name
	}
	return id
}

// Render writes the landing page to w.
func (s *LandingSet) Render(w io.Writer, id string, p *LandingPage) error {
	if s == nil {
		return fmt.Errorf("landing templates are not loaded")
	}
	t := s.sets[id]
	if t == nil {
		return fmt.Errorf("unknown landing template %q", id)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, p); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// LandingAssetPath returns a stable URL for the shared landing stylesheet.
func LandingAssetPath(version string) string {
	if version == "" {
		return path.Join("/assets/landing.css")
	}
	return path.Join("/assets/landing.css") + "?v=" + version
}
