package theme

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

// MaxThemeFileSize caps a single editable theme file.
const MaxThemeFileSize = 512 << 10

var editableExts = map[string]bool{
	".html": true,
	".css":  true,
	".js":   true,
	".yaml": true,
	".svg":  true,
}

// ThemeFile describes one editable file inside a theme directory.
type ThemeFile struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Editable bool      `json:"editable"`
}

func (s *Set) hasEmbedded(id string) bool {
	if s.embedded == nil {
		return false
	}
	if _, err := fs.Sub(s.embedded, id); err != nil {
		return false
	}
	return true
}

// EnsureDisk makes sure a theme exists on disk so it can be edited. Built-in
// themes are materialised from the embedded copy on first edit.
func (s *Set) EnsureDisk(id string) error {
	if s.diskDir == "" {
		return errors.New("theme editing needs a data directory")
	}
	dir := filepath.Join(s.diskDir, id)
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return nil
	}
	if !s.hasEmbedded(id) {
		return fmt.Errorf("theme %q has no on-disk copy", id)
	}
	return s.RestoreBuiltin(id)
}

// Files lists editable files of a theme (relative slash paths).
func (s *Set) Files(id string) ([]ThemeFile, error) {
	if err := s.EnsureDisk(id); err != nil {
		return nil, err
	}
	root := filepath.Join(s.diskDir, id)
	out := make([]ThemeFile, 0, 16)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		ext := strings.ToLower(path.Ext(rel))
		if !editableExts[ext] {
			return nil
		}
		if strings.HasSuffix(rel, ".bak") {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, ThemeFile{Path: rel, Size: st.Size(), Modified: st.ModTime(), Editable: true})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// safeRel validates a relative theme file path.
func (s *Set) safeRel(rel string) (string, error) {
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	if rel == "" {
		return "", errors.New("path is required")
	}
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, "\x00") {
		return "", errors.New("invalid path")
	}
	clean := path.Clean(rel)
	if clean != rel || clean == "." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", errors.New("invalid path")
	}
	if !editableExts[strings.ToLower(path.Ext(clean))] {
		return "", errors.New("file type is not editable")
	}
	return clean, nil
}

// ReadFile returns the content of one theme file.
func (s *Set) ReadFile(id, rel string) ([]byte, error) {
	clean, err := s.safeRel(rel)
	if err != nil {
		return nil, err
	}
	if err := s.EnsureDisk(id); err != nil {
		return nil, err
	}
	target := filepath.Join(s.diskDir, id, filepath.FromSlash(clean))
	st, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("file not found")
	}
	if st.Size() > MaxThemeFileSize {
		return nil, errors.New("file is too large to edit")
	}
	return os.ReadFile(target)
}

// WriteFile validates, backs up and writes one theme file, then reloads the set.
func (s *Set) WriteFile(id, rel string, data []byte) error {
	clean, err := s.safeRel(rel)
	if err != nil {
		return err
	}
	if len(data) > MaxThemeFileSize {
		return errors.New("file is too large")
	}
	if err := s.validateFile(id, clean, data); err != nil {
		return err
	}
	if err := s.EnsureDisk(id); err != nil {
		return err
	}
	target := filepath.Join(s.diskDir, id, filepath.FromSlash(clean))
	old, oldErr := os.ReadFile(target)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return err
	}
	if err := s.Reload(); err != nil {
		// Put the previous content back so a broken edit cannot take the site down.
		if oldErr == nil {
			_ = os.WriteFile(target, old, 0o644)
		} else {
			_ = os.Remove(target)
		}
		_ = s.Reload()
		return fmt.Errorf("theme reload failed, change reverted: %w", err)
	}
	return nil
}

// RestoreFile restores one file (or the whole theme when rel is empty) from the
// embedded copy and reloads the set.
func (s *Set) RestoreFile(id, rel string) error {
	if strings.TrimSpace(rel) == "" {
		if err := s.RestoreBuiltin(id); err != nil {
			return err
		}
		return s.Reload()
	}
	clean, err := s.safeRel(rel)
	if err != nil {
		return err
	}
	if !s.hasEmbedded(id) {
		return fmt.Errorf("theme %q has no built-in files", id)
	}
	src, err := fs.Sub(s.embedded, id)
	if err != nil {
		return err
	}
	data, err := fs.ReadFile(src, clean)
	if err != nil {
		return fmt.Errorf("file is not part of the built-in theme")
	}
	if err := s.EnsureDisk(id); err != nil {
		return err
	}
	target := filepath.Join(s.diskDir, id, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return err
	}
	return s.Reload()
}

// Reload re-reads every theme from disk, swapping the maps in place so existing
// *Set holders (server, renderer) see the new templates without re-wiring.
func (s *Set) Reload() error {
	next, err := Load(s.embedded, s.diskDir)
	if err != nil {
		return err
	}
	s.themes = next.themes
	s.order = next.order
	return nil
}

func (s *Set) validateFile(id, rel string, data []byte) error {
	switch strings.ToLower(path.Ext(rel)) {
	case ".html":
		tpl := template.New(path.Base(rel)).Funcs(templateFuncs(id))
		if _, err := tpl.Parse(string(data)); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
	case ".yaml":
		switch path.Base(rel) {
		case "theme.yaml":
			var t Theme
			if err := yaml.Unmarshal(data, &t); err != nil {
				return fmt.Errorf("theme.yaml: %w", err)
			}
			if strings.TrimSpace(t.ID) == "" {
				return errors.New("theme.yaml: id is required")
			}
			if strings.TrimSpace(t.Name) == "" {
				return errors.New("theme.yaml: name is required")
			}
		case "settings.yaml":
			var sf settingsFile
			if err := yaml.Unmarshal(data, &sf); err != nil {
				return fmt.Errorf("settings.yaml: %w", err)
			}
		default:
			var v any
			if err := yaml.Unmarshal(data, &v); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
		}
	}
	return nil
}
