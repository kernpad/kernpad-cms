package plugin_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"kernpad/internal/db"
	"kernpad/internal/plugin"
	"kernpad/internal/store"
)

func TestUpgradeAndRollback(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "t.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	mgr, err := plugin.New(context.Background(), store.New(database), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close(context.Background())

	base, err := os.ReadFile(filepath.Join("..", "..", "plugins", "catalog", "hello-badge.kpkg"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := mgr.Install(ctx, "hello-badge.kpkg", bytes.NewReader(base))
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if first.Version != "1.0.0" {
		t.Fatalf("base version = %s", first.Version)
	}
	if err := mgr.Enable(ctx, first.ID); err != nil {
		t.Fatalf("enable: %v", err)
	}

	upgraded := repackWithVersion(t, base, "1.0.1")
	p2, from, err := mgr.Upgrade(ctx, "hello-badge-1.0.1.kpkg", bytes.NewReader(upgraded))
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if from != "1.0.0" || p2.Version != "1.0.1" {
		t.Fatalf("from=%s to=%s", from, p2.Version)
	}
	if !p2.Enabled {
		t.Fatal("upgrade should keep the plugin enabled")
	}
	if !mgr.HasBackup(first.ID) || mgr.BackupVersion(first.ID) != "1.0.0" {
		t.Fatalf("backup missing or wrong: %q", mgr.BackupVersion(first.ID))
	}
	// Two more upgrades keep a 3-deep backup history: 1.0.2 > 1.0.1 > 1.0.0.
	for _, v := range []string{"1.0.2", "1.0.3"} {
		if _, _, err := mgr.Upgrade(ctx, "hello-badge-"+v+".kpkg", bytes.NewReader(repackWithVersion(t, base, v))); err != nil {
			t.Fatalf("upgrade to %s: %v", v, err)
		}
	}
	if got := mgr.BackupVersions(first.ID); len(got) != 3 || got[0] != "1.0.2" || got[1] != "1.0.1" || got[2] != "1.0.0" {
		t.Fatalf("backup chain = %v", got)
	}
	if !bytes.Contains([]byte(mgr.SlotHTML(ctx, "footer", nil)), []byte("hello-badge")) {
		t.Fatal("upgraded plugin does not render")
	}

	// Three rollbacks walk the history back to the original version.
	for _, want := range []string{"1.0.2", "1.0.1", "1.0.0"} {
		p, err := mgr.Rollback(ctx, first.ID)
		if err != nil {
			t.Fatalf("rollback to %s: %v", want, err)
		}
		if p.Version != want || !p.Enabled {
			t.Fatalf("rollback version=%s want=%s enabled=%v", p.Version, want, p.Enabled)
		}
	}
	if mgr.HasBackup(first.ID) {
		t.Fatal("backup should be consumed by rollback")
	}
	if _, err := mgr.Rollback(ctx, first.ID); !errors.Is(err, plugin.ErrNoBackup) {
		t.Fatalf("rollback without backup err = %v", err)
	}

	older := repackWithVersion(t, base, "0.9.0")
	if _, _, err := mgr.Upgrade(ctx, "old.kpkg", bytes.NewReader(older)); !errors.Is(err, plugin.ErrVersionNotNewer) {
		t.Fatalf("older upgrade err = %v", err)
	}
	if _, err := mgr.Rollback(ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rollback missing err = %v", err)
	}
}

// repackWithVersion rewrites manifest.yaml inside an existing .kpkg.
func repackWithVersion(t *testing.T, src []byte, version string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		name := f.Name
		if filepath.Base(name) == "manifest.yaml" {
			var mf map[string]any
			if err := yaml.Unmarshal(data, &mf); err != nil {
				t.Fatal(err)
			}
			mf["version"] = version
			data, err = yaml.Marshal(mf)
			if err != nil {
				t.Fatal(err)
			}
		}
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
