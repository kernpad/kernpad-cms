package theme

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Pack limits keep a hostile .zip from exhausting memory or disk.
const (
	packMaxBytes     = 20 << 20 // compressed upload size
	packMaxUnpacked  = 60 << 20 // total uncompressed
	packMaxFiles     = 1000
	packMaxFileBytes = 10 << 20
)

var (
	// ErrThemeExists is returned when importing a theme whose id is already installed.
	ErrThemeExists = errors.New("theme id already exists")
	// ErrThemePackInvalid marks a malformed or unsafe theme package.
	ErrThemePackInvalid = errors.New("invalid theme package")
	// ErrThemeNotFound is returned for unknown theme ids.
	ErrThemeNotFound = errors.New("theme not found")
	themeIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
)

// Export zips the on-disk form of a theme (materialising built-ins first).
func (s *Set) Export(id string) (data []byte, filename string, err error) {
	t, ok := s.themes[id]
	if !ok {
		return nil, "", ErrThemeNotFound
	}
	if err := s.EnsureDisk(id); err != nil {
		return nil, "", err
	}
	root := s.themeDir(id)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err = filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		w, err := zw.Create(rel)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	})
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, "", err
	}
	return buf.Bytes(), fmt.Sprintf("%s-%s.zip", t.ID, sanitizeVersion(t.Version)), nil
}

// ImportZip installs a theme package and returns the new theme id.
func (s *Set) ImportZip(data []byte) (string, error) {
	if len(data) == 0 || len(data) > packMaxBytes {
		return "", fmt.Errorf("%w: size must be 1 byte..%d MiB", ErrThemePackInvalid, packMaxBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
	}
	if len(zr.File) == 0 || len(zr.File) > packMaxFiles {
		return "", fmt.Errorf("%w: file count must be 1..%d", ErrThemePackInvalid, packMaxFiles)
	}
	prefix := zipCommonPrefix(zr)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	// First pass: find theme.yaml and the id, without touching disk.
	var meta []byte
	var total int64
	for _, f := range zr.File {
		name := strings.TrimPrefix(cleanZipName(f.Name), prefix)
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if !safePackPath(name) {
			return "", fmt.Errorf("%w: unsafe path %q", ErrThemePackInvalid, f.Name)
		}
		if f.UncompressedSize64 > packMaxFileBytes {
			return "", fmt.Errorf("%w: %s is larger than %d MiB", ErrThemePackInvalid, name, packMaxFileBytes>>20)
		}
		total += int64(f.UncompressedSize64)
		if total > packMaxUnpacked {
			return "", fmt.Errorf("%w: package expands beyond %d MiB", ErrThemePackInvalid, packMaxUnpacked>>20)
		}
		if name == "theme.yaml" {
			rc, err := f.Open()
			if err != nil {
				return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
			}
			meta, err = io.ReadAll(io.LimitReader(rc, 1<<20))
			rc.Close()
			if err != nil {
				return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
			}
		}
	}
	if len(meta) == 0 {
		return "", fmt.Errorf("%w: theme.yaml is missing at package root", ErrThemePackInvalid)
	}
	th, err := parseThemeYAML(meta)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
	}
	if !themeIDPattern.MatchString(th.ID) {
		return "", fmt.Errorf("%w: theme id must match %s", ErrThemePackInvalid, themeIDPattern)
	}
	if th.Name == "" {
		return "", fmt.Errorf("%w: theme name is required", ErrThemePackInvalid)
	}
	if _, exists := s.themes[th.ID]; exists {
		return "", ErrThemeExists
	}
	if s.diskDir == "" {
		return "", errors.New("theme import is unavailable")
	}

	tmp, err := os.MkdirTemp(s.diskDir, ".import-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	for _, f := range zr.File {
		name := strings.TrimPrefix(cleanZipName(f.Name), prefix)
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		dst, err := safeJoin(tmp, name)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.Create(dst)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, cerr := io.Copy(out, io.LimitReader(rc, packMaxFileBytes+1))
		out.Close()
		rc.Close()
		if cerr != nil {
			return "", cerr
		}
	}

	// Validate templates before publishing the directory.
	if _, err := loadTheme(os.DirFS(tmp), th.ID, "disk", tmp); err != nil {
		return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
	}

	final := s.themeDir(th.ID)
	if _, err := os.Stat(final); err == nil {
		return "", ErrThemeExists
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	if err := s.Reload(); err != nil {
		_ = os.RemoveAll(final)
		_ = s.Reload()
		return "", fmt.Errorf("%w: %v", ErrThemePackInvalid, err)
	}
	return th.ID, nil
}

func (s *Set) themeDir(id string) string { return filepath.Join(s.diskDir, id) }

func safePackPath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	clean := path.Clean(name)
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." {
		return false
	}
	return true
}

func safeJoin(root, name string) (string, error) {
	if !safePackPath(name) {
		return "", fmt.Errorf("unsafe path %q", name)
	}
	dst := filepath.Join(root, filepath.FromSlash(path.Clean(name)))
	rel, err := filepath.Rel(root, dst)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path escapes root: %q", name)
	}
	return dst, nil
}

func zipCommonPrefix(zr *zip.Reader) string {
	prefix := ""
	for _, f := range zr.File {
		name := strings.TrimSuffix(cleanZipName(f.Name), "/")
		if name == "" {
			continue
		}
		top := strings.SplitN(name, "/", 2)
		if len(top) < 2 {
			return ""
		}
		if prefix == "" {
			prefix = top[0]
			continue
		}
		if top[0] != prefix {
			return ""
		}
	}
	return prefix
}

func parseThemeYAML(raw []byte) (*Theme, error) {
	var t Theme
	if err := yaml.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("parse theme.yaml: %w", err)
	}
	return &t, nil
}

func sanitizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "0"
	}
	var b strings.Builder
	for _, r := range v {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "0"
	}
	return b.String()
}

func cleanZipName(n string) string {
	for strings.HasPrefix(n, "./") {
		n = n[2:]
	}
	return n
}
