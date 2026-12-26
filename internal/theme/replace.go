package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Versions returns the manifest version of every installed theme.
func (s *Set) Versions() map[string]string {
	out := map[string]string{}
	for _, t := range s.All() {
		out[t.ID] = t.Version
	}
	return out
}

// ReplaceZip installs data over the theme with the given id. The previous
// directory is kept as a sibling backup until the new copy validates.
func (s *Set) ReplaceZip(id string, data []byte) error {
	if s.diskDir == "" {
		return fmt.Errorf("theme import is unavailable")
	}
	dir := s.themeDir(id)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("theme %q is not installed on disk", id)
	}
	bak := filepath.Join(s.diskDir, fmt.Sprintf(".backup-%s-%d", id, time.Now().UnixNano()))
	if err := os.Rename(dir, bak); err != nil {
		return err
	}
	if err := s.Reload(); err != nil {
		_ = os.Rename(bak, dir)
		_ = s.Reload()
		return err
	}
	newID, err := s.ImportZip(data)
	if err != nil {
		if newID != "" {
			_ = os.RemoveAll(filepath.Join(s.diskDir, newID))
		}
		_ = os.Rename(bak, dir)
		_ = s.Reload()
		return err
	}
	if newID != id {
		_ = os.RemoveAll(filepath.Join(s.diskDir, newID))
		_ = os.Rename(bak, dir)
		_ = s.Reload()
		return fmt.Errorf("%w: package id %q does not match %q", ErrThemePackInvalid, newID, id)
	}
	_ = os.RemoveAll(bak)
	return nil
}
