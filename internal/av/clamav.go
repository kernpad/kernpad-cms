// Package av provides a small ClamAV (clamd) INSTREAM client used to scan
// uploaded files. It has no external dependencies and fails with an error when
// the scanner is unreachable so callers can decide whether to fail open.
package av

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Scan streams data to a clamd instance over TCP (INSTREAM protocol).
// It returns infected=true with the signature name when malware is detected,
// (false, "", nil) for a clean file, and an error when the scanner cannot be
// reached or returns an unexpected reply.
func Scan(addr string, data []byte, timeout time.Duration) (infected bool, signature string, err error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return false, "", errors.New("clamav address is empty")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false, "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return false, "", err
	}
	const chunk = 32 * 1024
	for off := 0; off < len(data); off += chunk {
		end := off + chunk
		if end > len(data) {
			end = len(data)
		}
		part := data[off:end]
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(part)))
		if _, err := conn.Write(size[:]); err != nil {
			return false, "", err
		}
		if _, err := conn.Write(part); err != nil {
			return false, "", err
		}
	}
	var zero [4]byte
	if _, err := conn.Write(zero[:]); err != nil {
		return false, "", err
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil {
		return false, "", err
	}
	text := strings.TrimSpace(strings.TrimRight(string(reply), "\x00"))
	switch {
	case strings.HasSuffix(text, "OK"):
		return false, "", nil
	case strings.HasSuffix(text, "FOUND"):
		sig := strings.TrimSuffix(text, "FOUND")
		sig = strings.TrimSpace(sig)
		sig = strings.TrimPrefix(sig, "stream:")
		sig = strings.TrimSpace(sig)
		return true, sig, nil
	default:
		return false, "", fmt.Errorf("clamav: unexpected reply %q", text)
	}
}
