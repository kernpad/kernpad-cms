package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
)

func TestRotateSettingsKey(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "k.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := New(database)
	if err := st.SetDataDir(dir); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.SetSettings(ctx, map[string]string{
		"mail.password": "smtp-secret",
		"site.title":    "Kernpad",
	}); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "settings.key")
	oldKey, err := os.ReadFile(keyPath)
	if err != nil || len(oldKey) != 32 {
		t.Fatalf("settings.key missing: %v", err)
	}
	var oldCipher string
	if err := database.QueryRowContext(ctx, `SELECT value FROM kp_settings WHERE name='mail.password'`).Scan(&oldCipher); err != nil {
		t.Fatal(err)
	}

	n, err := st.RotateSettingsKey(ctx)
	if err != nil {
		t.Fatalf("rotate failed: %v", err)
	}
	if n < 1 {
		t.Fatalf("expected at least one re-encrypted secret, got %d", n)
	}
	newKey, err := os.ReadFile(keyPath)
	if err != nil || len(newKey) != 32 {
		t.Fatalf("new settings.key missing: %v", err)
	}
	if string(newKey) == string(oldKey) {
		t.Fatal("settings.key did not change")
	}
	var newCipher string
	if err := database.QueryRowContext(ctx, `SELECT value FROM kp_settings WHERE name='mail.password'`).Scan(&newCipher); err != nil {
		t.Fatal(err)
	}
	if newCipher == oldCipher || len(newCipher) < 7 || newCipher[:7] != "enc:v1:" {
		t.Fatal("secret was not re-encrypted with the new key")
	}
	got := st.Settings(ctx)
	if got["mail.password"] != "smtp-secret" || got["site.title"] != "Kernpad" {
		t.Fatalf("settings lost after rotation: %#v", got)
	}
}

func TestSharedPageCache(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "k.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := New(database)
	ctx := context.Background()
	now := time.Now()
	exp := now.Add(time.Hour).Unix()

	if err := st.PutSharedPage(ctx, "page:/", []byte("<html>home</html>"), `{"Content-Type":"text/html"}`, exp, 10); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSharedPage(ctx, "page:/", 10, now)
	if err != nil || got == nil || string(got.Body) != "<html>home</html>" {
		t.Fatalf("shared cache hit failed: %v %#v", err, got)
	}
	// Epoch mismatch invalidates and removes the entry.
	got, err = st.GetSharedPage(ctx, "page:/", 11, now)
	if err != nil || got != nil {
		t.Fatalf("epoch mismatch should miss: %v %#v", err, got)
	}
	if cnt, _, err := st.SharedPageStats(ctx, now.Unix()); err != nil || cnt != 0 {
		t.Fatalf("stale entry not cleaned: %v %d", err, cnt)
	}
	if err := st.PutSharedPage(ctx, "page:/a", []byte("a"), "{}", exp, 11); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSharedPage(ctx, "page:/b", []byte("bb"), "{}", now.Add(-time.Minute).Unix(), 11); err != nil {
		t.Fatal(err)
	}
	if cnt, size, err := st.SharedPageStats(ctx, now.Unix()); err != nil || cnt != 1 || size != 1 {
		t.Fatalf("unexpected stats: cnt=%d size=%d err=%v", cnt, size, err)
	}
	if removed, err := st.CleanupSharedPages(ctx, now.Unix()); err != nil || removed != 1 {
		t.Fatalf("cleanup removed=%d err=%v", removed, err)
	}
	if err := st.PurgeSharedPages(ctx); err != nil {
		t.Fatal(err)
	}
	if cnt, _, _ := st.SharedPageStats(ctx, now.Unix()); cnt != 0 {
		t.Fatalf("purge left %d rows", cnt)
	}
}
