package server_test

import (
	"net/http"
	"regexp"
	"testing"
)

func TestAdminIndexInlineScriptHasCSPNonce(t *testing.T) {
	h := newHarness(t)
	resp, err := h.anon().client.Get(h.ts.URL + "/admin/login")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	cspNonce := regexp.MustCompile(`nonce-([a-f0-9]+)`).FindStringSubmatch(csp)
	if len(cspNonce) != 2 {
		t.Fatalf("CSP missing nonce: %q", csp)
	}
	body := make([]byte, 64*1024)
	n, _ := resp.Body.Read(body)
	body = body[:n]
	scriptNonce := regexp.MustCompile(`<script nonce="([a-f0-9]+)">`).FindSubmatch(body)
	if len(scriptNonce) != 2 {
		t.Fatalf("admin index inline script missing nonce")
	}
	if string(scriptNonce[1]) != cspNonce[1] {
		t.Fatalf("script nonce %q does not match CSP nonce %q", scriptNonce[1], cspNonce[1])
	}
}
