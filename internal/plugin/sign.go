package plugin

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Signing model
//
// A .kpkg is signed by its publisher with an Ed25519 key. The signature covers
// sha256(plugin.wasm), which is also what manifest.yaml records as `checksum`.
// Kernpad keeps a trust key (hex, 64 chars) in the `plugins.trust_key` setting.
//
//   - trust key configured + package signed  -> signature must verify or install is rejected
//   - trust key configured + unsigned        -> installs as "unsigned" (visible in the UI)
//   - no trust key                           -> signatures are recorded but not enforced

// ErrSignatureInvalid is returned when a package claims a signature that does
// not verify against the configured trust key.
var ErrSignatureInvalid = errors.New("插件签名校验失败")

// ParseTrustKey decodes a hex encoded Ed25519 public key.
func ParseTrustKey(hexKey string) (ed25519.PublicKey, error) {
	hexKey = strings.TrimSpace(hexKey)
	if hexKey == "" {
		return nil, errors.New("未配置信任公钥")
	}
	raw, err := hex.DecodeString(hexKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("信任公钥格式错误（需要 %d 位十六进制）", ed25519.PublicKeySize*2)
	}
	return ed25519.PublicKey(raw), nil
}

// VerifySignature checks a base64 Ed25519 signature over sha256(wasm).
func VerifySignature(pub ed25519.PublicKey, signatureB64 string, wasm []byte) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signatureB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrSignatureInvalid
	}
	sum := sha256.Sum256(wasm)
	if !ed25519.Verify(pub, sum[:], sig) {
		return ErrSignatureInvalid
	}
	return nil
}

// SignWasm produces the base64 signature a publisher puts into manifest.yaml.
func SignWasm(priv ed25519.PrivateKey, wasm []byte) string {
	sum := sha256.Sum256(wasm)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))
}

// GenerateKey returns a new hex keypair (public, private).
func GenerateKey() (string, string, error) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return "", "", err
	}
	return hex.EncodeToString(pub), hex.EncodeToString(priv), nil
}
