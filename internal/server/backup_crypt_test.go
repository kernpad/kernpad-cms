package server

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupEncryptRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "payload.db")
	original := []byte("Kernpad backup payload \x00\x01 内容测试")
	if err := os.WriteFile(src, original, 0o600); err != nil {
		t.Fatal(err)
	}
	enc := filepath.Join(dir, "payload.db.enc")
	if err := encryptFile(src, enc, "correct horse battery staple"); err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !isEncryptedFile(enc) {
		t.Fatal("encrypted file does not carry the KPBK1 container")
	}
	plain, _ := os.ReadFile(enc)
	if bytes.Contains(plain, []byte("Kernpad backup payload")) {
		t.Fatal("plaintext leaked into encrypted file")
	}
	out := filepath.Join(dir, "restored.db")
	if err := decryptFile(enc, out, "correct horse battery staple"); err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	got, _ := os.ReadFile(out)
	if !bytes.Equal(got, original) {
		t.Fatal("decrypted payload mismatch")
	}
	if err := decryptFile(enc, filepath.Join(dir, "wrong.db"), "wrong passphrase"); err == nil {
		t.Fatal("decrypt with wrong passphrase must fail")
	}
}
