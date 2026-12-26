// Package theme loads Kernpad themes from an embedded filesystem and from the
// optional on-disk themes directory (which overrides embedded themes by id).
package theme

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Field describes one theme setting rendered as a form control in the admin.
type Field struct {
	Key     string   `yaml:"key" json:"key"`
	Label   string   `yaml:"label" json:"label"`
	Type    string   `yaml:"type" json:"type"` // text, textarea, color, select, switch, number, image
	Default string   `yaml:"default" json:"default"`
	Help    string   `yaml:"help" json:"help"`
	Options []Option `yaml:"options" json:"options"`
}

type Option struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
}

type Theme struct {
	ID          string  `yaml:"id" json:"id"`
	Name        string  `yaml:"name" json:"name"`
	Version     string  `yaml:"version" json:"version"`
	Author      string  `yaml:"author" json:"author"`
	Description string  `yaml:"description" json:"description"`
	Screenshot  string  `yaml:"screenshot" json:"screenshot"`
	Settings    []Field `yaml:"settings" json:"settings"`

	FS        fs.FS              `yaml:"-" json:"-"`
	Templates *template.Template `yaml:"-" json:"-"`
	Source    string             `yaml:"-" json:"source"`
	Dir       string             `yaml:"-" json:"-"`
}

type settingsFile struct {
	Settings []Field `yaml:"settings"`
}

// Set holds the installed themes.
type Set struct {
	themes   map[string]*Theme
	order    []string
	embedded fs.FS
	diskDir  string
}

// Load builds the theme set from embeddedFS (a tree of theme directories).
// If diskDir exists, themes found there shadow embedded themes with the same id.
func Load(embeddedFS fs.FS, diskDir string) (*Set, error) {
	s := &Set{themes: map[string]*Theme{}, embedded: embeddedFS, diskDir: diskDir}
	if embeddedFS != nil {
		entries, err := fs.ReadDir(embeddedFS, ".")
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				sub, err := fs.Sub(embeddedFS, e.Name())
				if err != nil {
					continue
				}
				t, err := loadTheme(sub, e.Name(), "builtin", "")
				if err != nil {
					return nil, err
				}
				s.add(t)
			}
		}
	}
	if diskDir != "" {
		if entries, err := os.ReadDir(diskDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(diskDir, e.Name())
				if _, err := os.Stat(filepath.Join(full, "theme.yaml")); err != nil {
					continue
				}
				t, err := loadTheme(os.DirFS(full), e.Name(), "disk", full)
				if err != nil {
					continue
				}
				s.add(t)
			}
		}
	}
	sort.Strings(s.order)
	return s, nil
}

// RestoreBuiltin overwrites the on-disk copy of a built-in theme with the
// files shipped in the binary, so a broken edit can be rolled back.
func (s *Set) RestoreBuiltin(id string) error {
	if s.embedded == nil || s.diskDir == "" {
		return errors.New("theme restore is unavailable")
	}
	src, err := fs.Sub(s.embedded, id)
	if err != nil {
		return fmt.Errorf("theme %q is not built in", id)
	}
	dst := filepath.Join(s.diskDir, id)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		target := filepath.Join(dst, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func (s *Set) add(t *Theme) {
	if _, ok := s.themes[t.ID]; !ok {
		s.order = append(s.order, t.ID)
	}
	s.themes[t.ID] = t
}

func (s *Set) Get(id string) *Theme {
	if t, ok := s.themes[id]; ok {
		return t
	}
	if t, ok := s.themes["nova"]; ok {
		return t
	}
	if len(s.order) > 0 {
		return s.themes[s.order[0]]
	}
	return nil
}

func (s *Set) All() []*Theme {
	out := make([]*Theme, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.themes[id])
	}
	return out
}

func loadTheme(fsys fs.FS, dirName, source, diskDir string) (*Theme, error) {
	raw, err := fs.ReadFile(fsys, "theme.yaml")
	if err != nil {
		return nil, fmt.Errorf("theme %s: read theme.yaml: %w", dirName, err)
	}
	var t Theme
	if err := yaml.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("theme %s: parse theme.yaml: %w", dirName, err)
	}
	if t.ID == "" {
		t.ID = dirName
	}
	// settings.yaml overrides the settings block of theme.yaml when present.
	if raw, err := fs.ReadFile(fsys, "settings.yaml"); err == nil {
		var sf settingsFile
		if yaml.Unmarshal(raw, &sf) == nil && len(sf.Settings) > 0 {
			t.Settings = sf.Settings
		}
	}
	t.FS = fsys
	t.Source = source
	t.Dir = diskDir
	tpl, err := parseTemplates(fsys, t.ID)
	if err != nil {
		return nil, fmt.Errorf("theme %s: %w", t.ID, err)
	}
	t.Templates = tpl
	return &t, nil
}

// parseTemplates parses templates/*.html and partials/*.html into one set.
// Functions that only need the theme id are bound at parse time; everything
// data dependent is resolved by the renderer into the page struct.
func parseTemplates(fsys fs.FS, themeID string) (*template.Template, error) {
	funcs := templateFuncs(themeID)

	root := template.New("root").Funcs(funcs)
	var files []string
	for _, dir := range []string{"templates", "partials"} {
		entries, err := fs.ReadDir(fsys, dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".html") {
				files = append(files, path.Join(dir, e.Name()))
			}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no templates found")
	}
	sort.Strings(files)
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		name := path.Base(f)
		if _, err := root.New(name).Parse(string(b)); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
	}
	return root, nil
}

// templateFuncs returns the parse-time template helpers shared by theme
// loading and the online editor validation.
func templateFuncs(themeID string) template.FuncMap {
	return template.FuncMap{
		"asset": func(p string) string { return "/themes/" + themeID + "/assets/" + strings.TrimPrefix(p, "/") },
		"date": func(t time.Time, layout string) string {
			if t.IsZero() {
				return ""
			}
			return t.Local().Format(layout)
		},
		"dateISO": func(t *time.Time) string {
			if t == nil {
				return ""
			}
			return t.Local().Format("2006-01-02")
		},
		"year":     func() int { return time.Now().Year() },
		"truncate": truncate,
		"add":      func(a, b int) int { return a + b },
		"sub":      func(a, b int) int { return a - b },
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i + 1
			}
			return out
		},
		"safeHTML":  func(s string) template.HTML { return template.HTML(s) },
		"toJSON":    func(v any) template.JS { b, _ := json.Marshal(v); return template.JS(b) },
		"lower":     strings.ToLower,
		"upper":     strings.ToUpper,
		"hasPrefix": strings.HasPrefix,
		"readingTime": func(s string) int {
			r := []rune(s)
			n := len(r)/400 + 1
			return n
		},
		"initials": func(s string) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) == 0 {
				return "K"
			}
			if len(r) >= 2 {
				return string(r[:2])
			}
			return string(r)
		},
		"avatarHue": func(s string) int {
			h := 0
			for _, c := range s {
				h = (h*31 + int(c)) % 360
			}
			return h
		},
		"dict": func(values ...any) map[string]any {
			m := make(map[string]any, len(values)/2)
			for i := 0; i+1 < len(values); i += 2 {
				if k, ok := values[i].(string); ok {
					m[k] = values[i+1]
				}
			}
			return m
		},
	}
}

func truncate(n int, s string) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Render executes the named template into buf.
func (t *Theme) Render(buf *bytes.Buffer, name string, data any) error {
	if t == nil || t.Templates == nil {
		return fmt.Errorf("theme not loaded")
	}
	return t.Templates.ExecuteTemplate(buf, name, data)
}

// Has reports whether the theme defines the named template.
func (t *Theme) Has(name string) bool {
	if t == nil || t.Templates == nil {
		return false
	}
	return t.Templates.Lookup(name) != nil
}

// ScreenshotURL returns the public URL of the theme screenshot.
func (t *Theme) ScreenshotURL() string {
	if t.Screenshot == "" {
		return ""
	}
	return "/themes/" + t.ID + "/" + t.Screenshot
}

// DefaultSettings merges the theme's declared defaults with stored values.
func (t *Theme) DefaultSettings(stored map[string]string) map[string]string {
	out := make(map[string]string, len(t.Settings))
	for _, f := range t.Settings {
		out[f.Key] = f.Default
	}
	for k, v := range stored {
		out[k] = v
	}
	return out
}

// TemplateNames lists the page templates the theme ships.
func (t *Theme) TemplateNames() []string {
	var out []string
	if t.Templates == nil {
		return out
	}
	for _, tpl := range t.Templates.Templates() {
		if strings.HasSuffix(tpl.Name(), ".html") {
			out = append(out, tpl.Name())
		}
	}
	return out
}
