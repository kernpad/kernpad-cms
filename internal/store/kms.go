package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// KMSConfig is persisted to data/kms.json when an external key management
// endpoint wraps the settings envelope key. The plaintext key is never sent to
// the KMS in a recoverable form without the endpoint's authorization.
type KMSConfig struct {
	Enabled    bool   `json:"enabled"`
	URL        string `json:"url"`
	Token      string `json:"token,omitempty"`
	KeyID      string `json:"key_id"`
	WrappedKey string `json:"wrapped_key"`
	KeyVersion int    `json:"key_version"`
	UpdatedAt  string `json:"updated_at"`
}

type kmsRequest struct {
	Action     string `json:"action"`
	KeyID      string `json:"key_id"`
	Plaintext  string `json:"plaintext,omitempty"`
	Ciphertext string `json:"ciphertext,omitempty"`
}

type kmsResponse struct {
	Ciphertext string `json:"ciphertext"`
	Plaintext  string `json:"plaintext"`
	Error      string `json:"error"`
}

func kmsConfigPath(dir string) string { return filepath.Join(dir, "kms.json") }

func keyVersionPath(dir string) string { return filepath.Join(dir, "settings.key.version") }

func readKMSConfig(dir string) (*KMSConfig, error) {
	raw, err := os.ReadFile(kmsConfigPath(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cfg KMSConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("kms.json 格式无效: %w", err)
	}
	return &cfg, nil
}

func writeKMSConfig(dir string, cfg *KMSConfig) error {
	if cfg.KeyVersion <= 0 {
		cfg.KeyVersion = 1
	}
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := kmsConfigPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, kmsConfigPath(dir)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func validKMSURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return true
}

func kmsCall(ctx context.Context, cfg *KMSConfig, req kmsRequest) (*kmsResponse, error) {
	if cfg == nil || !validKMSURL(cfg.URL) {
		return nil, errors.New("KMS 地址必须为 http(s) URL")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if cfg.Token != "" {
		hreq.Header.Set("Authorization", "Bearer "+cfg.Token)
	}
	cl := &http.Client{Timeout: 12 * time.Second}
	resp, err := cl.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("连接 KMS 失败: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("KMS 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var out kmsResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("KMS 响应格式错误: %w", err)
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return &out, nil
}

func kmsEncryptKey(ctx context.Context, cfg *KMSConfig, key []byte) (string, error) {
	out, err := kmsCall(ctx, cfg, kmsRequest{Action: "encrypt", KeyID: cfg.KeyID,
		Plaintext: base64.StdEncoding.EncodeToString(key)})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out.Ciphertext) == "" {
		return "", errors.New("KMS 未返回 ciphertext")
	}
	return out.Ciphertext, nil
}

func kmsDecryptKey(ctx context.Context, cfg *KMSConfig) ([]byte, error) {
	out, err := kmsCall(ctx, cfg, kmsRequest{Action: "decrypt", KeyID: cfg.KeyID, Ciphertext: cfg.WrappedKey})
	if err != nil {
		return nil, err
	}
	plain, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out.Plaintext))
	if err != nil {
		return nil, errors.New("KMS 返回的 plaintext 不是 base64")
	}
	if len(plain) != 32 {
		return nil, fmt.Errorf("KMS 解包后的密钥长度应为 32 字节，实际为 %d", len(plain))
	}
	return plain, nil
}

func currentKeyVersionLocked(dir string) int {
	if dir == "" {
		return 1
	}
	if cfg, err := readKMSConfig(dir); err == nil && cfg != nil && cfg.KeyVersion > 0 {
		return cfg.KeyVersion
	}
	if raw, err := os.ReadFile(keyVersionPath(dir)); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && n > 0 {
			return n
		}
	}
	return 1
}

func (s *Store) currentKeyVersion() int {
	s.cryptoMu.RLock()
	dir := s.dataDir
	s.cryptoMu.RUnlock()
	return currentKeyVersionLocked(dir)
}

// KeyVersion returns the current settings envelope key version.
func (s *Store) KeyVersion() int { return s.currentKeyVersion() }

func writeKeyVersion(dir string, n int) error {
	if n <= 0 {
		n = 1
	}
	return os.WriteFile(keyVersionPath(dir), []byte(strconv.Itoa(n)), 0o600)
}

// EnableKMS wraps the active settings key through the configured KMS endpoint
// and stores the config in data/kms.json. Plaintext settings.key remains as a
// local recovery copy for disable/export.
func (s *Store) EnableKMS(ctx context.Context, rawURL, token, keyID string) error {
	rawURL = strings.TrimSpace(rawURL)
	token = strings.TrimSpace(token)
	keyID = strings.TrimSpace(keyID)
	if !validKMSURL(rawURL) {
		return errors.New("KMS 地址必须为 http(s) URL")
	}
	if keyID == "" {
		return errors.New("KMS key_id 不能为空")
	}
	s.cryptoMu.Lock()
	defer s.cryptoMu.Unlock()
	if s.dataDir == "" || len(s.encKey) != 32 {
		return errors.New("设置加密密钥尚未加载")
	}
	version := 1
	if old, err := readKMSConfig(s.dataDir); err == nil && old != nil && old.KeyVersion > 0 {
		version = old.KeyVersion
	} else if raw, err := os.ReadFile(keyVersionPath(s.dataDir)); err == nil {
		if n, _ := strconv.Atoi(strings.TrimSpace(string(raw))); n > 0 {
			version = n
		}
	}
	cfg := &KMSConfig{Enabled: true, URL: rawURL, Token: token, KeyID: keyID, KeyVersion: version}
	wrapped, err := kmsEncryptKey(ctx, cfg, s.encKey)
	if err != nil {
		return err
	}
	cfg.WrappedKey = wrapped
	if err := ensureLocalKey(s.dataDir, s.encKey); err != nil {
		return err
	}
	if err := writeKMSConfig(s.dataDir, cfg); err != nil {
		return err
	}
	_ = writeKeyVersion(s.dataDir, version)
	return nil
}

// DisableKMS removes kms.json; the local settings.key stays active.
func (s *Store) DisableKMS() error {
	s.cryptoMu.Lock()
	defer s.cryptoMu.Unlock()
	if s.dataDir == "" {
		return nil
	}
	if len(s.encKey) == 32 {
		if err := ensureLocalKey(s.dataDir, s.encKey); err != nil {
			return err
		}
	}
	if err := os.Remove(kmsConfigPath(s.dataDir)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// KMSStatus summarizes the active settings key protection source.
func (s *Store) KMSStatus() map[string]any {
	s.cryptoMu.RLock()
	dir := s.dataDir
	s.cryptoMu.RUnlock()
	out := map[string]any{"version": 1, "source": "file", "enabled": false}
	if strings.TrimSpace(os.Getenv("KERNPAD_SETTINGS_KEY")) != "" {
		out["source"] = "env"
		out["env"] = true
		return out
	}
	if dir == "" {
		return out
	}
	out["version"] = s.currentKeyVersion()
	if cfg, err := readKMSConfig(dir); err == nil && cfg != nil && cfg.Enabled {
		out["enabled"] = true
		out["source"] = "kms"
		out["url"] = cfg.URL
		out["key_id"] = cfg.KeyID
		out["wrapped"] = cfg.WrappedKey != ""
		out["updated_at"] = cfg.UpdatedAt
		out["version"] = cfg.KeyVersion
	}
	return out
}

func ensureLocalKey(dir string, key []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "settings.key")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
