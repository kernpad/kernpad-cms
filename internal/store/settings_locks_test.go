package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
)

func TestSettingsEncryptionAtRest(t *testing.T) {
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
		"mail.password":         "smtp-secret",
		"mail.dkim_private_key": "-----BEGIN PRIVATE KEY-----",
		"site.title":            "Kernpad",
	}); err != nil {
		t.Fatal(err)
	}
	raw := map[string]string{}
	rows, err := database.QueryContext(ctx, `SELECT name, value FROM kp_settings`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		raw[k] = v
	}
	if raw["mail.password"] == "smtp-secret" || len(raw["mail.password"]) < 8 || raw["mail.password"][:7] != "enc:v1:" {
		t.Fatalf("password not encrypted at rest: %q", raw["mail.password"])
	}
	if len(raw["mail.dkim_private_key"]) < 7 || raw["mail.dkim_private_key"][:7] != "enc:v1:" {
		t.Fatalf("dkim key not encrypted at rest")
	}
	if raw["site.title"] != "Kernpad" {
		t.Fatalf("non-secret setting should stay plaintext")
	}
	got := st.Settings(ctx)
	if got["mail.password"] != "smtp-secret" {
		t.Fatalf("decrypted password = %q", got["mail.password"])
	}
	info, err := os.Stat(st.SettingsKeyFile())
	if err != nil || info.Size() != 32 {
		t.Fatalf("settings.key missing or wrong size: %v", err)
	}
}

func TestAcquireLockExclusive(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "k.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := New(database)
	ctx := context.Background()
	ok, err := st.AcquireLock(ctx, "worker:x", "owner-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("first acquire failed: %v %v", ok, err)
	}
	ok2, err := st.AcquireLock(ctx, "worker:x", "owner-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if ok2 {
		t.Fatal("second owner should not acquire a live lease")
	}
	if err := st.ReleaseLock(ctx, "worker:x", "owner-b"); err != nil {
		t.Fatal(err)
	}
	ok3, _ := st.AcquireLock(ctx, "worker:x", "owner-b", time.Minute)
	if ok3 {
		t.Fatal("wrong owner release must not free the lease")
	}
	if err := st.ReleaseLock(ctx, "worker:x", "owner-a"); err != nil {
		t.Fatal(err)
	}
	ok4, _ := st.AcquireLock(ctx, "worker:x", "owner-b", time.Minute)
	if !ok4 {
		t.Fatal("lease should be acquirable after proper release")
	}
}
