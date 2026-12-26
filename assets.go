// Package kernpad bundles the static assets, default theme, admin bundle and
// the bundled plugin catalog into the binary. It is the single source of
// embedded files; sub-packages receive fs.FS views of these trees to avoid
// go:embed path restrictions.
package kernpad

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

// Version is stamped at build time via -ldflags "-X kernpad.Version=1.0.0".
var Version = "1.0.0"

// FS holds assets/, themes/, landing/, plugins/ and web/admin/dist/ from the repository root.
//
//go:embed all:assets all:themes all:landing all:plugins all:web/admin/dist
var FS embed.FS

// DeployBundledPlugins copies the embedded plugin catalog into dir on first
// run so a standalone binary still offers a marketplace and a sample plugin.
func DeployBundledPlugins(dir string) error {
	catalog := filepath.Join(dir, "catalog")
	entries, err := fs.ReadDir(FS, "plugins/catalog")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(catalog, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		dst := filepath.Join(catalog, e.Name())
		data, err := FS.ReadFile("plugins/catalog/" + e.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// DeployBundledMarket copies the embedded theme market (index + packs) into
// dir on first run, so the market works offline without a remote index URL.
func DeployBundledMarket(dir string) error {
	src := "assets/market"
	entries, err := fs.ReadDir(FS, src)
	if err != nil {
		return err
	}
	dstDir := filepath.Join(dir, "market")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := FS.ReadFile(src + "/" + e.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dstDir, e.Name()), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
