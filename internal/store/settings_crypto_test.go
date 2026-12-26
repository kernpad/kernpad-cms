package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"kernpad/internal/db"
)

func TestSecretSettingKeyDetection(t *testing.T) {
	secrets := []string{
		"mail.password", "security.kms_token", "search.meili_key",
		"storage.secret_key", "ops.backup_passphrase", "ai.api_key",
		"oauth.provider_secret", "cache.redis_password",
	}
	for _, k := range secrets {
		if !IsSecretSettingKey(k) {
			t.Fatalf("expected %q to be treated as a secret", k)
		}
	}
	public := []string{"site.title", "site.language", "cache.page_ttl", "security.kms_key_id", "beian.icp_icon"}
	for _, k := range public {
		if IsSecretSettingKey(k) {
			t.Fatalf("expected %q to be public", k)
		}
	}
}

func TestSecurityKMSTokenEncryptedAtRest(t *testing.T) {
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
		"security.kms_token": "kms-token-secret",
		"site.title":         "Kernpad",
	}); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := database.QueryRowContext(ctx, `SELECT value FROM kp_settings WHERE name='security.kms_token'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, settingEncPrefix) || strings.Contains(stored, "kms-token-secret") {
		t.Fatalf("security.kms_token was not encrypted at rest: %q", stored)
	}
	if got := st.Settings(ctx); got["security.kms_token"] != "kms-token-secret" {
		t.Fatalf("secret did not round-trip: %q", got["security.kms_token"])
	}
}
