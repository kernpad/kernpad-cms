package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// Encrypted backups use a tiny container: magic "KPBK1" followed by chunks of
// [uint32 length][12 byte nonce][AES-256-GCM ciphertext]. Each chunk gets a
// fresh random nonce, so streaming a large database never repeats a nonce.
// The key is derived from the operator passphrase with SHA-256.
const backupMagic = "KPBK1"

func backupKey(passphrase string) []byte {
	sum := sha256.Sum256([]byte(passphrase))
	return sum[:]
}

func encryptFile(src, dst, passphrase string) error {
	if passphrase == "" {
		return fmt.Errorf("empty passphrase")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	block, err := aes.NewCipher(backupKey(passphrase))
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := out.Write([]byte(backupMagic)); err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			nonce := make([]byte, gcm.NonceSize())
			if _, err := rand.Read(nonce); err != nil {
				return err
			}
			sealed := gcm.Seal(nil, nonce, buf[:n], nil)
			var hdr [4]byte
			binary.BigEndian.PutUint32(hdr[:], uint32(len(sealed)))
			if _, err := out.Write(hdr[:]); err != nil {
				return err
			}
			if _, err := out.Write(nonce); err != nil {
				return err
			}
			if _, err := out.Write(sealed); err != nil {
				return err
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func isEncryptedFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, len(backupMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return string(head) == backupMagic
}

func decryptFile(src, dst, passphrase string) error {
	if passphrase == "" {
		return fmt.Errorf("empty passphrase")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	head := make([]byte, len(backupMagic))
	if _, err := io.ReadFull(in, head); err != nil || string(head) != backupMagic {
		return fmt.Errorf("不是加密备份文件")
	}
	block, err := aes.NewCipher(backupKey(passphrase))
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	var hdr [4]byte
	for {
		if _, err := io.ReadFull(in, hdr[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("备份文件不完整")
		}
		size := binary.BigEndian.Uint32(hdr[:])
		if size == 0 || size > 1<<20+64 {
			return fmt.Errorf("备份文件已损坏")
		}
		nonce := make([]byte, gcm.NonceSize())
		if _, err := io.ReadFull(in, nonce); err != nil {
			return fmt.Errorf("备份文件不完整")
		}
		sealed := make([]byte, size)
		if _, err := io.ReadFull(in, sealed); err != nil {
			return fmt.Errorf("备份文件不完整")
		}
		plain, derr := gcm.Open(nil, nonce, sealed, nil)
		if derr != nil {
			return fmt.Errorf("解密失败：密码不正确或文件已损坏")
		}
		if _, werr := out.Write(plain); werr != nil {
			return werr
		}
	}
}
