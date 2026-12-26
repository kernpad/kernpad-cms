package av

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func fakeClamd(t *testing.T, reply string, detectEicar bool) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				rd := bufio.NewReader(c)
				header, err := rd.ReadString(0)
				if err != nil || !strings.HasPrefix(header, "zINSTREAM") {
					return
				}
				infected := false
				for {
					var size [4]byte
					if _, err := io.ReadFull(rd, size[:]); err != nil {
						return
					}
					l := binary.BigEndian.Uint32(size[:])
					if l == 0 {
						break
					}
					chunk := make([]byte, l)
					if _, err := io.ReadFull(rd, chunk); err != nil {
						return
					}
					if detectEicar && strings.Contains(string(chunk), "EICAR") {
						infected = true
					}
				}
				if infected {
					_, _ = c.Write([]byte("stream: Eicar-Test-Signature FOUND\x00"))
				} else {
					_, _ = c.Write([]byte(reply))
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestScanClean(t *testing.T) {
	addr, done := fakeClamd(t, "stream: OK\x00", true)
	defer done()
	infected, _, err := Scan(addr, []byte("hello"), 2*time.Second)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if infected {
		t.Fatalf("expected clean")
	}
}

func TestScanInfected(t *testing.T) {
	addr, done := fakeClamd(t, "stream: OK\x00", true)
	defer done()
	infected, sig, err := Scan(addr, []byte("xxEICARxx"), 2*time.Second)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if !infected || sig != "Eicar-Test-Signature" {
		t.Fatalf("infected=%v sig=%q", infected, sig)
	}
}

func TestScanUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	if _, _, err := Scan(addr, []byte("x"), 200*time.Millisecond); err == nil {
		t.Fatalf("expected error for unreachable scanner")
	}
}
