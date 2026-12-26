package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kernpad/internal/model"
)

func verifySHA256Hex(data []byte, want string) error {
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(want)) {
		return fmt.Errorf("下载内容与市场给出的校验值不一致")
	}
	return nil
}

func (s *Server) themeBackupRoot() string {
	return filepath.Join(s.Cfg.DataDir, "theme-backups")
}

func copyThemeDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(out, in)
		if err := out.Close(); err != nil {
			return err
		}
		return cerr
	})
}

// backupTheme snapshots the on-disk theme into data/theme-backups (outside the
// themes scan directory so Load never picks the backup up as a real theme).
func (s *Server) backupTheme(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return "", fmt.Errorf("invalid theme id")
	}
	src := filepath.Join(s.Cfg.ThemeDir, id)
	if _, err := os.Stat(filepath.Join(src, "theme.yaml")); err != nil {
		return "", fmt.Errorf("theme %q is not installed on disk", id)
	}
	stamp := time.Now().UTC().Format("20060102-150405.000")
	dst := filepath.Join(s.themeBackupRoot(), id, stamp)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	if err := copyThemeDir(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return "", err
	}
	// Keep a bounded rollback stack.
	keep := 5
	if v := strings.TrimSpace(s.Store.Settings(context.Background())["theme.auto_update_keep"]); v != "" {
		if n := atoiSafe(v); n > 0 && n <= 20 {
			keep = n
		}
	}
	names, _ := s.themeBackupNames(id)
	for i := keep; i < len(names); i++ {
		_ = os.RemoveAll(filepath.Join(s.themeBackupRoot(), id, names[i]))
	}
	return stamp, nil
}

func atoiSafe(v string) int {
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// themeBackupNames returns backup stamps newest first.
func (s *Server) themeBackupNames(id string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.themeBackupRoot(), id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names, nil
}

func (s *Server) restoreThemeBackup(id, stamp string) error {
	if stamp == "" || strings.ContainsAny(stamp, `/\`) || stamp == "." || stamp == ".." {
		return fmt.Errorf("invalid backup name")
	}
	src := filepath.Join(s.themeBackupRoot(), id, stamp)
	if _, err := os.Stat(filepath.Join(src, "theme.yaml")); err != nil {
		return fmt.Errorf("backup not found")
	}
	target := filepath.Join(s.Cfg.ThemeDir, id)
	tmp := filepath.Join(s.Cfg.ThemeDir, "."+id+".rollback-"+time.Now().Format("20060102150405"))
	hadOld := false
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, tmp); err != nil {
			return err
		}
		hadOld = true
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		if hadOld {
			_ = os.Rename(tmp, target)
		}
		return err
	}
	if err := copyThemeDir(src, target); err != nil {
		_ = os.RemoveAll(target)
		if hadOld {
			_ = os.Rename(tmp, target)
		}
		_ = s.Themes.Reload()
		return err
	}
	if err := s.Themes.Reload(); err != nil {
		_ = os.RemoveAll(target)
		if hadOld {
			_ = os.Rename(tmp, target)
		}
		_ = s.Themes.Reload()
		return err
	}
	if hadOld {
		_ = os.RemoveAll(tmp)
	}
	return nil
}

func (s *Server) downloadThemeEntry(e themeEntry) ([]byte, error) {
	var data []byte
	var err error
	if strings.HasPrefix(e.DownloadURL, "builtin:") {
		name := strings.TrimPrefix(e.DownloadURL, "builtin:")
		if name == "" || strings.ContainsAny(name, `/\`) {
			return nil, fmt.Errorf("内置主题包名非法")
		}
		data, err = os.ReadFile(filepath.Join(s.Cfg.DataDir, "market", name))
		if err != nil {
			return nil, err
		}
	} else {
		client := &http.Client{Timeout: 60 * time.Second}
		resp, err2 := client.Get(e.DownloadURL)
		if err2 != nil {
			return nil, err2
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("下载返回 %d", resp.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, marketMaxPack+1))
		if err != nil {
			return nil, err
		}
	}
	if len(data) > marketMaxPack {
		return nil, fmt.Errorf("主题包超过 20 MB")
	}
	if e.SHA256 != "" {
		if err := verifySHA256Hex(data, e.SHA256); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (s *Server) applyThemeEntry(ctx context.Context, e themeEntry) (string, error) {
	data, err := s.downloadThemeEntry(e)
	if err != nil {
		return "", err
	}
	if _, ok := s.Themes.Versions()[e.ID]; ok {
		if _, err := s.backupTheme(e.ID); err != nil {
			return "", err
		}
		if err := s.Themes.ReplaceZip(e.ID, data); err != nil {
			return "", err
		}
		return "update", nil
	}
	if _, err := s.Themes.ImportZip(data); err != nil {
		return "", err
	}
	return "install", nil
}

// runThemeAutoUpdate upgrades installed themes that have a newer market entry
// when theme.auto_update=1, keeping a persistent rollback stack in data dir.
func (s *Server) runThemeAutoUpdate(ctx context.Context) {
	if s.Store.Settings(ctx)["theme.auto_update"] != "1" {
		return
	}
	idx, err := s.fetchThemeIndex()
	if err != nil {
		s.Logger.Warn("theme auto update: market unavailable", "err", err)
		return
	}
	installed := s.Themes.Versions()
	for _, e := range idx.Themes {
		if e.ID == "" || e.DownloadURL == "" || e.Version == "" {
			continue
		}
		cur, ok := installed[e.ID]
		if !ok || cur == e.Version {
			continue
		}
		mode, err := s.applyThemeEntry(ctx, e)
		if err != nil {
			s.Logger.Warn("theme auto update failed", "theme", e.ID, "err", err)
			continue
		}
		_ = s.Store.Audit(ctx, &model.Audit{Username: "system", Action: "theme.auto_" + mode, ObjectType: "theme", ObjectID: e.ID, Detail: e.Name + " " + e.Version})
		s.Logger.Info("theme auto updated", "theme", e.ID, "version", e.Version, "mode", mode)
	}
}
