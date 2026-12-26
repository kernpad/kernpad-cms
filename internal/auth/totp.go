package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// TOTP implements RFC 6238 (SHA-1, 6 digits, 30 second period), which is what
// every mainstream authenticator app expects. Only the verification side lives
// here; enrolment URLs are built by the HTTP layer.

// GenerateTOTPSecret returns a fresh base32 secret (160 bit, no padding).
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

func totpCounter(t time.Time) uint64 { return uint64(t.Unix() / 30) }

func hotp(secret string, counter uint64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("invalid totp secret: %w", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := (binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", code), nil
}

// TOTPCode returns the six digit code for the given instant.
func TOTPCode(secret string, t time.Time) (string, error) {
	return hotp(secret, totpCounter(t))
}

// VerifyTOTP accepts the current step and one step either side to tolerate
// clock drift, comparing in constant time.
func VerifyTOTP(secret, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	counter := totpCounter(now)
	for _, delta := range []int64{-1, 0, 1} {
		want, err := hotp(secret, uint64(int64(counter)+delta))
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// GenerateRecoveryCodes returns n single-use codes in xxxx-xxxx form. They are
// shown to the user once and only their SHA-256 hashes are stored.
func GenerateRecoveryCodes(n int) []string {
	const alphabet = "23456789abcdefghjkmnpqrstuvwxyz" // no ambiguous 0/o/1/i/l
	out := make([]string, 0, n)
	buf := make([]byte, 8)
	for i := 0; i < n; i++ {
		if _, err := rand.Read(buf); err != nil {
			continue
		}
		var b strings.Builder
		for j, v := range buf {
			if j == 4 {
				b.WriteByte('-')
			}
			b.WriteByte(alphabet[int(v)%len(alphabet)])
		}
		out = append(out, b.String())
	}
	return out
}
