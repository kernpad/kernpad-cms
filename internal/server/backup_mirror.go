package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// mirrorBackup copies a finished backup to the configured off-site directory
// and verifies both copies hash identically. The mirror may be a NAS mount, a
// USB disk or any synced folder; no network protocol is assumed.
func mirrorBackup(src, mirrorDir, name string) (string, error) {
	mirrorDir = strings.TrimSpace(mirrorDir)
	if mirrorDir == "" {
		return "", fmt.Errorf("镜像目录为空")
	}
	if err := os.MkdirAll(mirrorDir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(mirrorDir, name)
	tmp := dst + ".part"
	if err := copyFile(src, tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", err
	}
	srcSum, err := fileSHA256(src)
	if err != nil {
		return "", err
	}
	dstSum, err := fileSHA256(dst)
	if err != nil {
		return "", err
	}
	if srcSum != dstSum {
		return "", fmt.Errorf("镜像校验失败：源 %s 与目标 %s 的 SHA-256 不一致", srcSum[:12], dstSum[:12])
	}
	return dst, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
