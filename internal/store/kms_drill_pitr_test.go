package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kernpad/internal/db"
)

func TestKMSSettingsKeyRoundTrip(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Action     string `json:"action"`
			KeyID      string `json:"key_id"`
			Plaintext  string `json:"plaintext"`
			Ciphertext string `json:"ciphertext"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Action {
		case "encrypt":
			_ = json.NewEncoder(w).Encode(map[string]string{"ciphertext": "wrapped:" + req.Plaintext})
		case "decrypt":
			plain := strings.TrimPrefix(req.Ciphertext, "wrapped:")
			_ = json.NewEncoder(w).Encode(map[string]string{"plaintext": plain})
		default:
			http.Error(w, "bad action", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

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
	if err := st.SetSettings(ctx, map[string]string{"mail.password": "smtp-secret"}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnableKMS(ctx, srv.URL, "secret-token", "key-1"); err != nil {
		t.Fatalf("enable KMS: %v", err)
	}
	status := st.KMSStatus()
	if status["enabled"] != true || status["source"] != "kms" || status["key_id"] != "key-1" {
		t.Fatalf("unexpected KMS status: %#v", status)
	}
	if atomic.LoadInt32(&calls) < 1 {
		t.Fatal("KMS encrypt was not called")
	}

	// Rotating the key must re-wrap through the KMS and bump the version.
	if _, err := st.RotateSettingsKey(ctx); err != nil {
		t.Fatalf("rotate with KMS: %v", err)
	}
	if st.KeyVersion() != 2 {
		t.Fatalf("expected key version 2, got %d", st.KeyVersion())
	}
	cfg, err := readKMSConfig(dir)
	if err != nil || cfg == nil || !strings.HasPrefix(cfg.WrappedKey, "wrapped:") {
		t.Fatalf("kms config not updated after rotate: %v %#v", err, cfg)
	}

	// Startup must be able to unwrap the key from the KMS even without the
	// local recovery copy, and decrypt existing secrets.
	if err := os.Remove(filepath.Join(dir, "settings.key")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	before := atomic.LoadInt32(&calls)
	st2 := New(database)
	if err := st2.SetDataDir(dir); err != nil {
		t.Fatalf("reload key through KMS: %v", err)
	}
	if atomic.LoadInt32(&calls) <= before {
		t.Fatal("expected KMS decrypt on startup")
	}
	if got := st2.Settings(ctx)["mail.password"]; got != "smtp-secret" {
		t.Fatalf("secret lost after KMS reload: %q", got)
	}

	if err := st2.DisableKMS(); err != nil {
		t.Fatalf("disable KMS: %v", err)
	}
	if st2.KMSStatus()["enabled"] != false {
		t.Fatal("KMS should be disabled")
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.key")); err != nil {
		t.Fatalf("local recovery key should be restored on disable: %v", err)
	}
}

func TestDrillRuns(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(db.SQLite, filepath.Join(dir, "k.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := New(database)
	ctx := context.Background()
	now := time.Now()
	for i, status := range []string{"ok", "failed"} {
		if err := st.AddDrillRun(ctx, &DrillRun{
			ID: "run-" + status, TriggerSource: "scheduled", Status: status,
			Backup: "kernpad-site.tar.gz", Summary: "demo", DurationMs: int64(100 + i),
			CreatedAt: now.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		}); err != nil {
			t.Fatalf("add drill run: %v", err)
		}
	}
	items, err := st.ListDrillRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "run-failed" || items[1].Status != "ok" {
		t.Fatalf("unexpected drill runs: %#v", items)
	}
}

func TestPITREncryptedSettingStillMasked(t *testing.T) {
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
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	enc, err := encryptWithKey("value", key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, settingEncPrefix) {
		t.Fatal("expected enc prefix")
	}
	if got := decryptWithKey(enc, key); got != "value" {
		t.Fatalf("decrypt failed: %q", got)
	}
	if _, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, settingEncPrefix)); err != nil {
		t.Fatalf("invalid encoding: %v", err)
	}
	_ = st
}
