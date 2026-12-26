package db

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestLogicalDumpCrossDriverMigration(t *testing.T) {
	dir := t.TempDir()
	src, err := Open(SQLite, filepath.Join(dir, "src.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := Open(SQLite, filepath.Join(dir, "dst.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	ctx := context.Background()
	if _, err := src.ExecContext(ctx, `INSERT INTO kp_settings(name,value,updated_at) VALUES(?,?,?)`, "site.title", "迁移测试", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.DumpTo(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	// Pretend the dump came from MySQL; the regular restore must still refuse it.
	dumpJSON := bytes.Replace(buf.Bytes(), []byte(`"driver":"sqlite"`), []byte(`"driver":"mysql"`), 1)
	if _, err := dst.RestoreFrom(ctx, bytes.NewReader(dumpJSON)); err == nil {
		t.Fatal("normal restore should reject a foreign driver dump")
	}
	if _, err := dst.RestoreFromMigration(ctx, bytes.NewReader(dumpJSON)); err != nil {
		t.Fatalf("migration restore failed: %v", err)
	}
	var title string
	if err := dst.QueryRowContext(ctx, `SELECT value FROM kp_settings WHERE name='site.title'`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "迁移测试" {
		t.Fatalf("title = %q", title)
	}
}

func TestLogicalDumpOlderSchemaMigration(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	src, err := Open(SQLite, filepath.Join(dir, "src-old.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.ExecContext(ctx, `INSERT INTO kp_settings(name,value,updated_at) VALUES(?,?,?)`, "site.title", "旧结构迁移", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := src.DumpTo(ctx, &raw); err != nil {
		t.Fatal(err)
	}
	var dump Dump
	if err := json.Unmarshal(raw.Bytes(), &dump); err != nil {
		t.Fatal(err)
	}
	if dump.SchemaVersion < 2 {
		t.Fatalf("unexpected schema version %d", dump.SchemaVersion)
	}
	dump.SchemaVersion-- // simulate a dump created by an older migrator
	oldJSON, err := json.Marshal(dump)
	if err != nil {
		t.Fatal(err)
	}

	dst, err := Open(SQLite, filepath.Join(dir, "dst-new.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	curVer, err := dst.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a schema that gained one column and one table after the dump.
	if _, err := dst.ExecContext(ctx, `ALTER TABLE kp_settings ADD COLUMN future_col TEXT DEFAULT 'default'`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.ExecContext(ctx, `CREATE TABLE kp_future_table(id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.ExecContext(ctx, `INSERT INTO kp_future_table(id,v) VALUES(1,'stale')`); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.RestoreFrom(ctx, bytes.NewReader(oldJSON)); err == nil {
		t.Fatal("plain RestoreFrom should keep strict same-driver schema guard")
	}
	if _, err := dst.RestoreFromMigration(ctx, bytes.NewReader(oldJSON)); err != nil {
		t.Fatalf("older schema migration failed: %v", err)
	}
	var title, future string
	if err := dst.QueryRowContext(ctx, `SELECT value, future_col FROM kp_settings WHERE name='site.title'`).Scan(&title, &future); err != nil {
		t.Fatal(err)
	}
	if title != "旧结构迁移" || future != "default" {
		t.Fatalf("restored settings = %q / %q", title, future)
	}
	var stale int
	if err := dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_future_table`).Scan(&stale); err != nil {
		t.Fatal(err)
	}
	if stale != 0 {
		t.Fatalf("new table should be cleared on old-schema restore, rows=%d", stale)
	}
	if got, err := dst.SchemaVersion(ctx); err != nil || got != curVer {
		t.Fatalf("schema_version after restore = %d (%v), want %d", got, err, curVer)
	}
}
