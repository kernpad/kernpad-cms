package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func TestContentCreateAndUpdateLanguageAndAccess(t *testing.T) {
	h := newHarness(t)
	if code, body := h.get("/install"); code != 200 {
		t.Fatalf("install page: %d %s", code, tail(body, 200))
	}
	code, body := h.postForm("/install", url.Values{
		"site_title": {"Kernpad 测试"}, "username": {"admin"},
		"email": {"admin@example.com"}, "password": {"Kernpad@2026"}, "sample": {"1"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("install: %d %s", code, tail(body, 300))
	}
	code, body = h.postJSON("/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "Kernpad@2026",
	})
	if code != 200 {
		t.Fatalf("login: %d %s", code, tail(body, 300))
	}

	// Creating without lang/access should use safe defaults.
	code, body = h.postJSON("/api/v1/content", map[string]any{
		"type": "post", "title": "默认语言与可见范围", "content_raw": "hello",
	})
	if code != http.StatusCreated {
		t.Fatalf("create default: %d %s", code, tail(body, 300))
	}
	var defaults struct {
		ID     string `json:"id"`
		Lang   string `json:"lang"`
		Access string `json:"access"`
	}
	if err := json.Unmarshal([]byte(body), &defaults); err != nil {
		t.Fatal(err)
	}
	if defaults.Lang != "zh-CN" || defaults.Access != "public" {
		t.Fatalf("defaults = lang:%q access:%q", defaults.Lang, defaults.Access)
	}

	// Creating with explicit lang/access should persist them.
	code, body = h.postJSON("/api/v1/content", map[string]any{
		"type": "post", "title": "English Draft", "content_raw": "# hello",
		"status": "draft", "lang": "en", "access": "members",
		"custom_type": "note", "custom_fields": map[string]any{"client": "ACME"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create explicit: %d %s", code, tail(body, 300))
	}
	var created struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
		Lang    string `json:"lang"`
		Access  string `json:"access"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Lang != "en" || created.Access != "members" {
		t.Fatalf("created = %+v", created)
	}

	code, body = h.get("/api/v1/content/" + created.ID)
	if code != 200 {
		t.Fatalf("get: %d %s", code, tail(body, 300))
	}
	var fetched struct {
		Lang   string `json:"lang"`
		Access string `json:"access"`
	}
	if err := json.Unmarshal([]byte(body), &fetched); err != nil {
		t.Fatal(err)
	}
	if fetched.Lang != "en" || fetched.Access != "members" {
		t.Fatalf("fetched = %+v", fetched)
	}

	// Updating lang/access should persist as well.
	code, body = h.putJSON("/api/v1/content/"+created.ID, map[string]any{
		"type": "post", "title": "English Draft Updated", "content_raw": "# updated",
		"status": "draft", "lang": "zh-CN", "access": "public", "version": created.Version,
	})
	if code != 200 {
		t.Fatalf("update: %d %s", code, tail(body, 300))
	}
	var updated struct {
		Lang    string `json:"lang"`
		Access  string `json:"access"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal([]byte(body), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Lang != "zh-CN" || updated.Access != "public" || updated.Version <= created.Version {
		t.Fatalf("updated = %+v", updated)
	}
}
