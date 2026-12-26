package server_test

import (
	"net/http"
	"strings"
	"testing"
)

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestMaintenanceMode: enabling site.maintenance turns public pages into a
// 503 maintenance screen while signed-in administrators keep access.
func TestMaintenanceMode(t *testing.T) {
	h := newHarness(t)
	if code, body := h.postJSON("/api/v1/install", map[string]any{
		"site_title": "Maint", "username": "m_admin", "email": "m@example.com", "password": "MaintPass123",
	}); code != http.StatusOK {
		t.Fatalf("install: %d %s", code, body)
	}
	if code, body := h.postJSON("/api/v1/auth/login", map[string]any{
		"username": "m_admin", "password": "MaintPass123",
	}); code != http.StatusOK {
		t.Fatalf("login: %d %s", code, body)
	}
	if code, body := h.putJSON("/api/v1/settings", map[string]any{
		"settings": map[string]string{
			"site.maintenance":         "1",
			"site.maintenance_message": "临时维护，十分钟后回来。",
		},
	}); code != http.StatusOK {
		t.Fatalf("settings: %d %s", code, body)
	}

	// Administrator still renders the site.
	if code, body := h.get("/"); code != http.StatusOK || !strings.Contains(body, "Maint") {
		t.Fatalf("admin home: %d len=%d", code, len(body))
	}

	// Anonymous visitor is blocked by the gate.
	anon := h.anon()
	code, body := anon.get("/")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("anon home: %d %s", code, body[:minInt(200, len(body))])
	}
	if !strings.Contains(body, "站点正在维护") || !strings.Contains(body, "临时维护") {
		t.Fatalf("maintenance body missing copy: %s", body[:minInt(300, len(body))])
	}
	if c := anon.lastHeader.Get("Content-Type"); !strings.Contains(c, "text/html") {
		t.Fatalf("content type: %q", c)
	}
	if ra := anon.lastHeader.Get("Retry-After"); ra != "300" {
		t.Fatalf("retry-after: %q", ra)
	}

	// API returns a JSON 503 rather than HTML.
	code, body = anon.get("/api/v1/content")
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "maintenance") {
		t.Fatalf("api: %d %s", code, body[:minInt(200, len(body))])
	}

	// Turning it off restores normal pages.
	if code, body := h.putJSON("/api/v1/settings", map[string]any{
		"settings": map[string]string{"site.maintenance": "0"},
	}); code != http.StatusOK {
		t.Fatalf("disable: %d %s", code, body)
	}
	if code, _ := anon.get("/"); code != http.StatusOK {
		t.Fatalf("anon home after disable: %d", code)
	}
}
