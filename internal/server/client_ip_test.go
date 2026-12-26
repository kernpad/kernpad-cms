package server

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPUsesRightmostProxyHop(t *testing.T) {
	// A request relayed by our local reverse proxy: the left-most XFF entries
	// are client-controlled and must not be used as the rate-limit identity.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:43210"
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.7")
	if got := clientIP(r); got != "203.0.113.7" {
		t.Fatalf("clientIP with spoofed XFF prefix = %q, want 203.0.113.7", got)
	}
	r.Header.Set("X-Forwarded-For", "not-an-ip")
	r.Header.Set("X-Real-IP", "203.0.113.8")
	if got := clientIP(r); got != "203.0.113.8" {
		t.Fatalf("clientIP with invalid XFF = %q, want 203.0.113.8", got)
	}
}

func TestClientIPIgnoresHeadersFromPublicPeer(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "198.51.100.9:3333"
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	r.Header.Set("X-Real-IP", "203.0.113.8")
	if got := clientIP(r); got != "198.51.100.9" {
		t.Fatalf("clientIP from public peer = %q, want 198.51.100.9", got)
	}
}
