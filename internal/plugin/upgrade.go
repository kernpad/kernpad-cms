package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"kernpad/internal/model"
	"kernpad/internal/store"
)

// ErrVersionNotNewer is returned when an upgrade package does not carry a
// higher version than the installed one.
var ErrVersionNotNewer = errors.New("新版本号必须高于当前版本")

// ErrNoBackup is returned by Rollback when no previous version was kept.
var ErrNoBackup = errors.New("没有可回滚的版本")

// Upgrade installs a newer package over an existing plugin, keeping the
// currently installed files in <id>.bak so Rollback can restore them.
func (m *Manager) Upgrade(ctx context.Context, filename string, r io.Reader) (*model.Plugin, string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxPackageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxPackageBytes {
		return nil, "", fmt.Errorf("插件包不能超过 40MB")
	}
	mf, err := m.manifestFromZip(data)
	if err != nil {
		return nil, "", err
	}
	existing, err := m.store.PluginByID(ctx, mf.ID)
	if errors.Is(err, store.ErrNotFound) {
		p, ierr := m.Install(ctx, filename, bytes.NewReader(data))
		return p, "", ierr
	}
	if err != nil {
		return nil, "", err
	}
	if compareVersions(mf.Version, existing.Version) <= 0 {
		return nil, existing.Version, fmt.Errorf("%w（包内 %s，已安装 %s）", ErrVersionNotNewer, mf.Version, existing.Version)
	}
	dir := filepath.Join(m.dir, mf.ID)
	bak := dir + ".bak"
	// Keep up to three previous versions: bak (newest) → bak2 → bak3.
	_ = os.RemoveAll(dir + ".bak3")
	if _, err := os.Stat(dir + ".bak2"); err == nil {
		_ = os.Rename(dir+".bak2", dir+".bak3")
	}
	if _, err := os.Stat(bak); err == nil {
		_ = os.Rename(bak, dir+".bak2")
	}
	if err := os.RemoveAll(bak); err != nil {
		return nil, existing.Version, err
	}
	if err := copyPluginDir(dir, bak); err != nil {
		return nil, existing.Version, fmt.Errorf("备份旧版本失败: %w", err)
	}
	p, err := m.Install(ctx, filename, bytes.NewReader(data))
	if err != nil {
		// Put the old files back so a failed upgrade never leaves a half plugin.
		_ = os.RemoveAll(dir)
		_ = os.Rename(bak, dir)
		return nil, existing.Version, err
	}
	p.InstalledAt = existing.InstalledAt
	if err := m.store.UpsertPlugin(ctx, p); err != nil {
		return nil, existing.Version, err
	}
	if existing.Enabled {
		m.unload(ctx, mf.ID)
		if err := m.Enable(ctx, mf.ID); err != nil {
			return p, existing.Version, fmt.Errorf("升级完成但重新启用失败: %w", err)
		}
		p.Enabled = true
	}
	m.log.add("插件 %s 已从 %s 升级到 %s", mf.ID, existing.Version, mf.Version)
	return p, existing.Version, nil
}

// Rollback restores the previous package kept by Upgrade.
func (m *Manager) Rollback(ctx context.Context, id string) (*model.Plugin, error) {
	existing, err := m.store.PluginByID(ctx, id)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(m.dir, id)
	bak := dir + ".bak"
	if _, err := os.Stat(filepath.Join(bak, "manifest.yaml")); err != nil {
		return nil, ErrNoBackup
	}
	mf, err := readManifestFile(filepath.Join(bak, "manifest.yaml"))
	if err != nil {
		return nil, fmt.Errorf("备份的 manifest 损坏: %w", err)
	}
	tmp := dir + ".old"
	_ = os.RemoveAll(tmp)
	if err := os.Rename(dir, tmp); err != nil {
		return nil, err
	}
	if err := os.Rename(bak, dir); err != nil {
		_ = os.Rename(tmp, dir)
		return nil, err
	}
	// Pop the history chain: bak2 → bak, bak3 → bak2.
	if _, err := os.Stat(dir + ".bak2"); err == nil {
		_ = os.Rename(dir+".bak2", bak)
	}
	if _, err := os.Stat(dir + ".bak3"); err == nil {
		_ = os.Rename(dir+".bak3", dir+".bak2")
	}
	_ = os.RemoveAll(tmp)

	manifest, _ := json.Marshal(mf)
	sum := ""
	if wasm, err := os.ReadFile(filepath.Join(dir, "plugin.wasm")); err == nil {
		h := sha256.Sum256(wasm)
		sum = hex.EncodeToString(h[:])
	}
	p := &model.Plugin{
		ID: existing.ID, Name: mf.Name, Version: mf.Version, Manifest: string(manifest),
		Dir: dir, Enabled: existing.Enabled, Status: existing.Status,
		Signature: mf.Signature, Checksum: sum, InstalledAt: existing.InstalledAt,
	}
	if err := m.store.UpsertPlugin(ctx, p); err != nil {
		return nil, err
	}
	if existing.Enabled {
		m.unload(ctx, id)
		if err := m.Enable(ctx, id); err != nil {
			return p, fmt.Errorf("已回滚但重新加载失败: %w", err)
		}
	}
	m.log.add("插件 %s 已回滚到 %s", id, mf.Version)
	return p, nil
}

// HasBackup reports whether a rollback target exists for the plugin.
func (m *Manager) HasBackup(id string) bool {
	if id == "" || strings.ContainsAny(id, `/\\`) {
		return false
	}
	_, err := os.Stat(filepath.Join(m.dir, id+".bak", "manifest.yaml"))
	return err == nil
}

// BackupVersion returns the version held in the rollback slot ("" if none).
func (m *Manager) BackupVersion(id string) string {
	vs := m.BackupVersions(id)
	if len(vs) == 0 {
		return ""
	}
	return vs[0]
}

// BackupVersions lists the rollback chain, newest first (at most 3).
func (m *Manager) BackupVersions(id string) []string {
	out := []string{}
	if id == "" || strings.ContainsAny(id, `/\\`) {
		return out
	}
	for _, suffix := range []string{".bak", ".bak2", ".bak3"} {
		mf, err := readManifestFile(filepath.Join(m.dir, id+suffix, "manifest.yaml"))
		if err != nil {
			continue
		}
		out = append(out, mf.Version)
	}
	return out
}

// manifestFromZip reads and validates manifest.yaml without touching disk.
func (m *Manager) manifestFromZip(data []byte) (Manifest, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Manifest{}, fmt.Errorf("不是有效的 .kpkg 包")
	}
	for _, f := range zr.File {
		name := path.Clean(strings.TrimPrefix(f.Name, "/"))
		if path.Base(name) != "manifest.yaml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return Manifest{}, err
		}
		raw, err := io.ReadAll(io.LimitReader(rc, 64<<10))
		rc.Close()
		if err != nil {
			return Manifest{}, err
		}
		var mf Manifest
		if err := yaml.Unmarshal(raw, &mf); err != nil {
			return Manifest{}, fmt.Errorf("manifest.yaml 解析失败")
		}
		if err := m.validateManifest(&mf); err != nil {
			return Manifest{}, err
		}
		return mf, nil
	}
	return Manifest{}, fmt.Errorf("插件包缺少 manifest.yaml")
}

func readManifestFile(p string) (Manifest, error) {
	raw, err := os.ReadFile(p)
	if err != nil {
		return Manifest{}, err
	}
	var mf Manifest
	if err := yaml.Unmarshal(raw, &mf); err != nil {
		return Manifest{}, err
	}
	return mf, nil
}

// compareVersions compares dotted numeric versions. Non-numeric suffixes are
// ignored ("1.0.0-beta" == "1.0.0").
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimSpace(v)
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, s := range strings.Split(v, ".") {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, n)
	}
	return out
}

// unload closes the running instance without touching the enabled flag, so a
// freshly written package can be loaded under the same module name.
func (m *Manager) unload(ctx context.Context, id string) {
	m.mu.Lock()
	inst := m.loaded[id]
	delete(m.loaded, id)
	delete(m.enabled, id)
	m.mu.Unlock()
	if inst != nil {
		_ = inst.module.Close(ctx)
		inst.compiled.Close(ctx)
	}
}

func copyPluginDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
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
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
