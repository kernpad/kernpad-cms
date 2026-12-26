package store

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrSettingsKeyEnv is returned when the settings key is injected through the
// environment; rotating the on-disk key would not change the active key.
var ErrSettingsKeyEnv = errors.New("settings key is provided by KERNPAD_SETTINGS_KEY; rotate it outside the application")

// RotateSettingsKey generates a new random settings envelope key, re-encrypts
// every secret row in kp_settings and atomically swaps data/settings.key.
// Previously exported backups remain readable through their companion key.
func (s *Store) RotateSettingsKey(ctx context.Context) (int, error) {
	if strings.TrimSpace(os.Getenv("KERNPAD_SETTINGS_KEY")) != "" {
		return 0, ErrSettingsKeyEnv
	}
	s.cryptoMu.Lock()
	count, err := s.rotateSettingsKeyLocked(ctx)
	s.cryptoMu.Unlock()
	if err != nil {
		return 0, err
	}
	if rerr := s.ReloadSettings(ctx); rerr != nil {
		return count, rerr
	}
	return count, nil
}

func (s *Store) rotateSettingsKeyLocked(ctx context.Context) (int, error) {
	if s.dataDir == "" || len(s.encKey) != 32 {
		return 0, errors.New("设置加密密钥尚未加载")
	}
	oldKey := append([]byte(nil), s.encKey...)
	rows, err := s.DB.QueryContext(ctx, `SELECT name, value FROM kp_settings`)
	if err != nil {
		return 0, err
	}
	type kv struct{ k, v string }
	var secretRows []kv
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return 0, err
		}
		if IsSecretSettingKey(k) && v != "" {
			secretRows = append(secretRows, kv{k, v})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	newKey := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, newKey); err != nil {
		return 0, err
	}
	oldKMS, kmsErr := readKMSConfig(s.dataDir)
	if kmsErr != nil {
		return 0, kmsErr
	}
	var kmsOldRaw []byte
	if oldKMS != nil && oldKMS.Enabled {
		kmsOldRaw, _ = os.ReadFile(kmsConfigPath(s.dataDir))
	}
	version := currentKeyVersionLocked(s.dataDir) + 1
	var newKMS *KMSConfig
	if oldKMS != nil && oldKMS.Enabled {
		wrapped, werr := kmsEncryptKey(ctx, oldKMS, newKey)
		if werr != nil {
			return 0, fmt.Errorf("KMS 包裹新设置密钥失败: %w", werr)
		}
		cp := *oldKMS
		cp.WrappedKey = wrapped
		cp.KeyVersion = version
		newKMS = &cp
	}
	type upd struct{ k, v string }
	updates := make([]upd, 0, len(secretRows))
	for _, row := range secretRows {
		plain := row.v
		if strings.HasPrefix(row.v, settingEncPrefix) {
			plain = decryptWithKey(row.v, oldKey)
			if plain == "" {
				return 0, fmt.Errorf("无法解密设置项 %s，请确认 settings.key 正确", row.k)
			}
		}
		enc, err := encryptWithKey(plain, newKey)
		if err != nil {
			return 0, err
		}
		updates = append(updates, upd{row.k, enc})
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE kp_settings SET value=?, updated_at=? WHERE name=?`, u.v, Now(), u.k); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}
	keyPath := filepath.Join(s.dataDir, "settings.key")
	if err := s.writeSettingsKeyFile(keyPath, newKey); err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	if newKMS != nil {
		if err := writeKMSConfig(s.dataDir, newKMS); err != nil {
			_ = tx.Rollback()
			_ = s.writeSettingsKeyFile(keyPath, oldKey)
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		// The database still contains old-key ciphertext; restore the old key.
		_ = s.writeSettingsKeyFile(keyPath, oldKey)
		if kmsOldRaw != nil {
			_ = os.WriteFile(kmsConfigPath(s.dataDir), kmsOldRaw, 0o600)
		} else if newKMS != nil {
			_ = os.Remove(kmsConfigPath(s.dataDir))
		}
		return 0, err
	}
	_ = writeKeyVersion(s.dataDir, version)
	s.encKey = newKey
	return len(updates), nil
}

func (s *Store) writeSettingsKeyFile(path string, key []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".rotate-tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
