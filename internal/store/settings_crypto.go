package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const settingEncPrefix = "enc:v1:"

// IsSecretSettingKey reports whether a settings key contains secret material
// that should be encrypted at rest and masked from non-privileged readers.
func IsSecretSettingKey(key string) bool {
	k := strings.ToLower(key)
	if strings.Contains(k, "secret") || strings.Contains(k, "password") || strings.Contains(k, "passphrase") || strings.Contains(k, "private_key") {
		return true
	}
	return strings.HasSuffix(k, ".api_key") || strings.HasSuffix(k, ".token") ||
		strings.HasSuffix(k, ".pass") || strings.HasSuffix(k, ".key") ||
		strings.HasSuffix(k, "_api_key") || strings.HasSuffix(k, "_token") ||
		strings.HasSuffix(k, "_pass") || strings.HasSuffix(k, "_key") ||
		strings.HasSuffix(k, "_secret") || strings.HasSuffix(k, "_password") ||
		k == "search.meili_key"
}

// SetDataDir configures the store's data directory and loads or creates the
// settings encryption key. Safe to call multiple times.
func (s *Store) SetDataDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	key, err := loadSettingsKey(dir)
	if err != nil {
		return err
	}
	s.cryptoMu.Lock()
	s.dataDir = dir
	s.encKey = key
	s.cryptoMu.Unlock()
	// Migrate legacy plaintext secrets once at startup.
	_ = s.EncryptExistingSettings(context.Background())
	return s.ReloadSettings(context.Background())
}

func loadSettingsKey(dir string) ([]byte, error) {
	if raw := strings.TrimSpace(os.Getenv("KERNPAD_SETTINGS_KEY")); raw != "" {
		if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
		if b, err := base64.RawStdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
		if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
		return nil, errors.New("KERNPAD_SETTINGS_KEY 必须是 32 字节的 base64 或 64 位 hex")
	}
	if cfg, err := readKMSConfig(dir); err == nil && cfg != nil && cfg.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		key, derr := kmsDecryptKey(ctx, cfg)
		if derr != nil {
			return nil, fmt.Errorf("KMS 解包设置密钥失败: %w", derr)
		}
		if err := ensureLocalKey(dir, key); err != nil {
			return nil, err
		}
		if cfg.KeyVersion > 0 {
			_ = writeKeyVersion(dir, cfg.KeyVersion)
		}
		return key, nil
	} else if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "settings.key")
	if b, err := os.ReadFile(path); err == nil {
		return parseSettingsKeyFile(b)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	// Write the key to a temp file first, then atomically link it into place.
	// Other replicas racing on first start can only ever observe a complete
	// 32-byte key, never the zero-length/partial window of an open+write.
	tmp, err := os.CreateTemp(dir, ".settings.key-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if _, err := tmp.Write(key); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmpName, path); err == nil {
		return key, nil
	} else if !os.IsExist(err) {
		// Some filesystems do not support hard links; fall back to an exclusive
		// create. Readers below retry on transient parse failures.
		f, ferr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if ferr == nil {
			if _, werr := f.Write(key); werr != nil {
				_ = f.Close()
				return nil, werr
			}
			if cerr := f.Close(); cerr != nil {
				return nil, cerr
			}
			return key, nil
		}
		if !os.IsExist(ferr) {
			return nil, ferr
		}
	}
	// Another replica won the first-start race; wait briefly for its key
	// instead of generating a second one. A partial write may briefly fail to
	// parse, so retry until the file is a complete valid key.
	var lastErr error
	for i := 0; i < 100; i++ {
		b, rerr := os.ReadFile(path)
		if rerr == nil {
			if parsed, perr := parseSettingsKeyFile(b); perr == nil {
				return parsed, nil
			} else {
				lastErr = perr
			}
		} else {
			lastErr = rerr
		}
		time.Sleep(20 * time.Millisecond)
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("settings.key 尚未就绪")
}

func parseSettingsKeyFile(b []byte) ([]byte, error) {
	if len(b) == 32 {
		// Raw 32-byte key (legacy format): do not trim whitespace bytes,
		// they are valid random key material.
		return b, nil
	}
	text := strings.TrimSpace(string(b))
	if len(text) == 32 {
		return []byte(text), nil
	}
	if dec, err := base64.StdEncoding.DecodeString(text); err == nil && len(dec) == 32 {
		return dec, nil
	}
	if dec, err := hex.DecodeString(text); err == nil && len(dec) == 32 {
		return dec, nil
	}
	return nil, errors.New("settings.key 格式无效")
}

func (s *Store) key() []byte {
	s.cryptoMu.RLock()
	defer s.cryptoMu.RUnlock()
	return append([]byte(nil), s.encKey...)
}

func encryptWithKey(plain string, key []byte) (string, error) {
	if len(key) == 0 || plain == "" {
		return plain, nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return plain, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return plain, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return plain, err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return settingEncPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptWithKey(value string, key []byte) string {
	if !strings.HasPrefix(value, settingEncPrefix) {
		return value
	}
	if len(key) == 0 {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, settingEncPrefix))
	if err != nil {
		return ""
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(raw) < gcm.NonceSize() {
		return ""
	}
	nonce, body := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

func (s *Store) encryptSetting(plain string) (string, error) {
	return encryptWithKey(plain, s.key())
}

func (s *Store) decryptSetting(value string) string {
	return decryptWithKey(value, s.key())
}

// EncryptExistingSettings upgrades plaintext secret rows in kp_settings to
// AES-256-GCM envelopes. Already-encrypted rows are left untouched.
func (s *Store) EncryptExistingSettings(ctx context.Context) error {
	if len(s.key()) == 0 {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT name, value FROM kp_settings`)
	if err != nil {
		return err
	}
	type row struct{ k, v string }
	var todo []row
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return err
		}
		if IsSecretSettingKey(k) && v != "" && !strings.HasPrefix(v, settingEncPrefix) {
			todo = append(todo, row{k, v})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range todo {
		enc, err := s.encryptSetting(r.v)
		if err != nil {
			return err
		}
		if _, err := s.DB.ExecContext(ctx, s.DB.D.Rebind(`UPDATE kp_settings SET value=?, updated_at=? WHERE name=?`), enc, Now(), r.k); err != nil {
			return err
		}
	}
	return nil
}

// EncryptValue exposes envelope encryption for callers that persist secrets
// outside kp_settings (for example plugin catalogs).
func (s *Store) EncryptValue(v string) (string, error) { return s.encryptSetting(v) }

// settingsKeyPath returns the companion key file location used by backups.
func (s *Store) SettingsKeyFile() string {
	s.cryptoMu.RLock()
	defer s.cryptoMu.RUnlock()
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "settings.key")
}
