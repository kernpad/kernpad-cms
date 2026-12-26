package plugin_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kernpad/internal/db"
	"kernpad/internal/plugin"
	"kernpad/internal/store"
)

func TestSamplePluginRuns(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "t.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)
	mgr, err := plugin.New(context.Background(), st, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close(context.Background())

	f, err := os.Open(filepath.Join("..", "..", "plugins", "catalog", "hello-badge.kpkg"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := mgr.Install(context.Background(), "hello-badge.kpkg", f)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if p.ID != "hello-badge" {
		t.Fatalf("id = %s", p.ID)
	}
	if err := mgr.Enable(context.Background(), "hello-badge"); err != nil {
		t.Fatalf("enable: %v", err)
	}
	html := string(mgr.SlotHTML(context.Background(), "footer", nil))
	if !strings.Contains(html, "hello-badge") {
		t.Fatalf("slot html = %q", html)
	}
}

func TestBrokenPluginRejected(t *testing.T) {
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
	if _, err := mgr.Install(context.Background(), "x.kpkg", strings.NewReader("not a zip")); err == nil {
		t.Fatal("expected invalid package error")
	}
}
