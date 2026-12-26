package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
	"kernpad/internal/store"
)

func writeTestSiteBundle(t *testing.T, manifest siteBundleManifest) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "site.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPreviewSiteBundleCrossDriver(t *testing.T) {
	path := writeTestSiteBundle(t, siteBundleManifest{
		Version: siteBundleVersion, AppVersion: "14.0.0", Driver: "mysql",
		SchemaVersion: 27, DBFile: "database/kernpad.kpjson", CreatedAt: time.Now(),
	})
	report, code, msg := previewSiteBundle(path, "site.tar.gz", "sqlite", 27)
	if code != "" || msg != "" {
		t.Fatalf("preview failed: %s %s", code, msg)
	}
	if report["compatible"] != true || report["will_convert"] != true {
		t.Fatalf("cross-driver bundle should be compatible with conversion: %#v", report)
	}
	if report["reason"] != "" {
		t.Fatalf("compatible bundle must not carry an error reason: %v", report["reason"])
	}

	// Older schema bundles are accepted by migration restore; newer ones are rejected.
	report, code, msg = previewSiteBundle(path, "site.tar.gz", "mysql", 28)
	if code != "" || msg != "" {
		t.Fatalf("preview failed: %s %s", code, msg)
	}
	if report["compatible"] != true {
		t.Fatalf("older schema bundle should be compatible via migration: %#v", report)
	}
	report, _, _ = previewSiteBundle(path, "site.tar.gz", "mysql", 26)
	if report["compatible"] != false || report["reason"] == "" {
		t.Fatalf("newer schema bundle should be incompatible: %#v", report)
	}
}

func TestPreviewLogicalCrossDriver(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dump.kpjson")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	enc := json.NewEncoder(gz)
	dump := db.Dump{
		Format: db.DumpFormat, Driver: "mysql", SchemaVersion: 27, CreatedAt: time.Now(),
		Tables: []db.DumpTable{{Name: "kp_content", Columns: []string{"id"}, Rows: [][]any{{1}}}},
	}
	if err := enc.Encode(dump); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	report, code, msg := s.previewLogical(context.Background(), path, "dump.kpjson", "sqlite", 27)
	if code != "" || msg != "" {
		t.Fatalf("preview failed: %s %s", code, msg)
	}
	if report["compatible"] != true || report["will_convert"] != true {
		t.Fatalf("cross-driver logical dump should convert: %#v", report)
	}
	report, _, _ = s.previewLogical(context.Background(), path, "dump.kpjson", "sqlite", 28)
	if report["compatible"] != true {
		t.Fatalf("older schema logical dump should be compatible: %#v", report)
	}
	report, _, _ = s.previewLogical(context.Background(), path, "dump.kpjson", "sqlite", 26)
	if report["compatible"] != false {
		t.Fatalf("newer schema logical dump should be incompatible: %#v", report)
	}
}

func TestPreviewSQLiteFileIsConvertible(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "k.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)
	if err := st.SetDataDir(dir); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backup.db")
	if err := os.WriteFile(backup, []byte("sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{DB: database, Store: st}
	report, code, msg := s.previewBackupFile(context.Background(), backup, "backup.db")
	if code != "" || msg != "" {
		t.Fatalf("preview failed: %s %s", code, msg)
	}
	if report["compatible"] != true {
		t.Fatalf("sqlite .db backup should be restorable on a sqlite site: %#v", report)
	}
	if report["will_convert"] != false {
		t.Fatalf("same-driver .db should not convert: %#v", report)
	}
}

func TestIsBackupFileNameIncludesSiteBundles(t *testing.T) {
	for _, name := range []string{
		"kernpad-site-20261216.tar.gz", "kernpad-site-20261216.tar.gz.enc",
		"kernpad-20261216.db", "kernpad-20261216.db.enc",
		"kernpad-20261216.kpjson", "kernpad-20261216.kpjson.enc",
	} {
		if !isBackupFileName(name) {
			t.Fatalf("%s should be recognised as a backup", name)
		}
	}
	for _, name := range []string{"x.txt", "x.sql", "x.tar.gz.bak", ""} {
		if isBackupFileName(name) {
			t.Fatalf("%s should not be recognised as a backup", name)
		}
	}
}
