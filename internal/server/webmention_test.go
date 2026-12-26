package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestOutgoingWebmentionTargets(t *testing.T) {
	html := `<a href="https://example.com/a">a</a>
<a href="https://example.com/a#x">dup</a>
<a href="http://127.0.0.1:18080/posts/x">self</a>
<a href="/relative">rel</a>
<a href="https://example.org/b">b</a>`
	got := outgoingWebmentionTargets(html, "http://127.0.0.1:18080/posts/hello", 10)
	if len(got) != 2 {
		t.Fatalf("want 2 targets, got %v", got)
	}
	if got[0] != "https://example.com/a" || got[1] != "https://example.org/b" {
		t.Fatalf("unexpected targets: %v", got)
	}
	if got := outgoingWebmentionTargets(html, "http://127.0.0.1:18080", 1); len(got) != 1 {
		t.Fatalf("limit not applied: %v", got)
	}
}

func TestDiscoverWebmentionEndpoint(t *testing.T) {
	h := http.Header{}
	h.Add("Link", `<https://example.com/wm>; rel="webmention"`)
	if got := discoverWebmentionEndpoint("https://example.com/post", h, nil); got != "https://example.com/wm" {
		t.Fatalf("link header endpoint: %q", got)
	}
	body := []byte(`<html><head><link rel="alternate webmention" href="/api/wm"></head></html>`)
	if got := discoverWebmentionEndpoint("https://example.com/post", http.Header{}, body); got != "https://example.com/api/wm" {
		t.Fatalf("html endpoint: %q", got)
	}
	if got := discoverWebmentionEndpoint("https://example.com/post", http.Header{}, []byte("<html></html>")); got != "" {
		t.Fatalf("expected empty endpoint, got %q", got)
	}
	// commas inside Link values must not break the parser
	h2 := http.Header{}
	h2.Add("Link", `<https://example.com/a,b>; rel="other", <https://example.com/wm2>; rel="webmention"`)
	if got := discoverWebmentionEndpoint("https://example.com/post", h2, nil); !strings.HasSuffix(got, "/wm2") {
		t.Fatalf("multi-link endpoint: %q", got)
	}
}
