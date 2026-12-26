package db

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"
)

// TestLogicalDumpRoundTrip exercises the portable dump used by MySQL and
// PostgreSQL backups on the SQLite backend (same code path, no server needed).
func TestLogicalDumpRoundTrip(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(SQLite, filepath.Join(dir, "src.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	mustExec(`INSERT INTO kp_settings(name,value,updated_at) VALUES(?,?,?)`, "site.title", "导出测试", now)
	mustExec(`INSERT INTO kp_settings(name,value,updated_at) VALUES(?,?,?)`, "appearance.footer_text", "", now)
	mustExec(`INSERT INTO kp_jobs(id,kind,payload,status,run_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		"job_1", "search.reindex", `{"a":1}`, "done", now, now, now)

	var buf bytes.Buffer
	if err := d.DumpTo(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("empty dump")
	}

	// Wipe and restore in place.
	mustExec(`DELETE FROM kp_settings`)
	mustExec(`DELETE FROM kp_jobs`)
	dump, err := d.RestoreFrom(ctx, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if dump.SchemaVersion <= 0 || dump.Driver != string(SQLite) {
		t.Fatalf("unexpected meta: %+v", dump)
	}
	var title string
	if err := d.QueryRowContext(ctx, `SELECT value FROM kp_settings WHERE name='site.title'`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "导出测试" {
		t.Fatalf("title = %q", title)
	}
	var payload string
	if err := d.QueryRowContext(ctx, `SELECT payload FROM kp_jobs WHERE id='job_1'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if payload != `{"a":1}` {
		t.Fatalf("payload = %q", payload)
	}
}

// TestLogicalDumpRejectsMismatch ensures a dump from another driver or schema
// cannot overwrite a live site by accident.
func TestLogicalDumpRejectsMismatch(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(SQLite, filepath.Join(dir, "src.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	var buf bytes.Buffer
	if err := d.DumpTo(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(buf.Bytes(), []byte(`"driver":"sqlite"`), []byte(`"driver":"mysql"`), 1)
	if _, err := d.RestoreFrom(ctx, bytes.NewReader(bad)); err == nil {
		t.Fatal("expected driver mismatch")
	}
	bad2 := bytes.Replace(buf.Bytes(), []byte(`"schema_version":`), []byte(`"schema_version":9`), 1)
	// keep JSON valid: the replacement produced "schema_version":96 maybe; just
	// assert that a non-numeric or wrong value is rejected.
	if _, err := d.RestoreFrom(ctx, bytes.NewReader(bad2)); err == nil {
		t.Fatal("expected schema mismatch or decode error")
	}
}
