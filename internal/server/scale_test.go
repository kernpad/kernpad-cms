package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

// TestScaleDatasetSmoke seeds a medium dataset through the public API and
// checks list/search rendering latency. Larger runs can opt in with
// KERNPAD_SCALE_POSTS (default 200; skipped with -short).
func TestScaleDatasetSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("scale dataset test skipped in -short mode")
	}
	n := 200
	if raw := os.Getenv("KERNPAD_SCALE_POSTS"); raw != "" {
		if _, err := fmt.Sscanf(raw, "%d", &n); err != nil || n < 1 || n > 5000 {
			t.Fatalf("invalid KERNPAD_SCALE_POSTS=%q", raw)
		}
	}
	h := newHarness(t)
	h.get("/install")
	code, body := h.postForm("/install", url.Values{
		"site_title": {"Scale QA"}, "username": {"admin"},
		"email": {"admin@example.com"}, "password": {"Kernpad@2026"}, "sample": {"0"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("install failed: %d %s", code, tail(body, 200))
	}
	if code, body := h.postJSON("/api/v1/auth/login", map[string]string{"username": "admin", "password": "Kernpad@2026"}); code != 200 {
		t.Fatalf("login: %d %s", code, tail(body, 200))
	}
	start := time.Now()
	for i := 0; i < n; i++ {
		code, body := h.postJSON("/api/v1/content", map[string]any{
			"type": "post", "title": fmt.Sprintf("规模测试文章 %04d", i),
			"content_raw": fmt.Sprintf("正文 %d 用于检索性能基准测试。", i),
			"status":      "published", "excerpt": "规模测试摘要",
		})
		if code != 201 && code != 200 {
			t.Fatalf("create post %d: %d %s", i, code, tail(body, 200))
		}
	}
	seedDur := time.Since(start)
	get := func(path string) time.Duration {
		s := time.Now()
		code, body := h.get(path)
		d := time.Since(s)
		if code != 200 {
			t.Fatalf("GET %s: %d %s", path, code, tail(body, 160))
		}
		return d
	}
	listDur := get("/api/v1/content?type=post&limit=50")
	searchDur := get("/search?q=" + url.QueryEscape("规模测试"))
	homeDur := get("/")
	t.Logf("scale dataset posts=%d seed=%s list=%s search=%s home=%s",
		n, seedDur.Round(time.Millisecond), listDur.Round(time.Millisecond),
		searchDur.Round(time.Millisecond), homeDur.Round(time.Millisecond))
}
