package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kernpad "kernpad"
	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/server"
	"kernpad/internal/store"
	"kernpad/internal/theme"
)

type harness struct {
	t          *testing.T
	ts         *httptest.Server
	client     *http.Client
	lastHeader http.Header
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Addr: "127.0.0.1:0", DataDir: dir, DBPath: filepath.Join(dir, "test.db"),
		MediaDir: filepath.Join(dir, "media"), ThemeDir: filepath.Join(dir, "themes"),
		PluginDir: filepath.Join(dir, "plugins"), BackupDir: filepath.Join(dir, "backups"),
		Env: "test", Secret: "test-secret", LogLevel: "error",
	}
	for _, d := range []string{cfg.MediaDir, cfg.PluginDir, cfg.BackupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	database, err := db.Open(db.SQLite, cfg.DBPath, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	st := store.New(database)
	themes, err := theme.Load(mustSub(t, "themes"), cfg.ThemeDir)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(cfg, database, st, themes, nil,
		mustSub(t, "web"), mustSub(t, "assets"), mustSub(t, "themes"), logger, "test")
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return &harness{t: t, ts: ts, client: client}
}

func mustSub(t *testing.T, dir string) fs.FS {
	t.Helper()
	sub, err := fs.Sub(kernpad.FS, dir)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func (h *harness) anon() *harness {
	jar, _ := cookiejar.New(nil)
	return &harness{t: h.t, ts: h.ts, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (h *harness) get(path string) (int, string) {
	h.t.Helper()
	resp, err := h.client.Get(h.ts.URL + path)
	if err != nil {
		h.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	h.lastHeader = resp.Header
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func (h *harness) csrf() string {
	for _, c := range h.client.Jar.Cookies(mustURL(h.ts.URL)) {
		if c.Name == "kp_csrf" {
			return c.Value
		}
	}
	return ""
}

func mustURL(raw string) *url.URL { u, _ := url.Parse(raw); return u }

func (h *harness) postForm(path string, vals url.Values) (int, string) {
	h.t.Helper()
	if vals == nil {
		vals = url.Values{}
	}
	if vals.Get("csrf") == "" {
		vals.Set("csrf", h.csrf())
	}
	resp, err := h.client.PostForm(h.ts.URL+path, vals)
	if err != nil {
		h.t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func (h *harness) postJSON(path string, payload any) (int, string) {
	h.t.Helper()
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", h.csrf())
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func (h *harness) putJSON(path string, payload any) (int, string) {
	h.t.Helper()
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPut, h.ts.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", h.csrf())
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatalf("PUT %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestInstallPublishAndServe(t *testing.T) {
	h := newHarness(t)

	code, body := h.get("/install")
	if code != 200 || !strings.Contains(body, "创建站点") {
		t.Fatalf("install page: %d", code)
	}
	code, body = h.postForm("/install", url.Values{
		"site_title": {"Kernpad 测试"}, "username": {"admin"},
		"email": {"admin@example.com"}, "password": {"Kernpad@2026"}, "sample": {"1"},
	})
	if code != http.StatusSeeOther {
		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/install", strings.NewReader(url.Values{
			"site_title": {"Kernpad 测试"}, "username": {"admin"},
			"email": {"admin@example.com"}, "password": {"Kernpad@2026"}, "sample": {"1"},
			"csrf": {h.csrf()},
		}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, _ := h.client.Do(req)
		loc := ""
		if resp != nil {
			loc = resp.Header.Get("Location")
		}
		t.Fatalf("install failed: %d loc=%q head=%s", code, loc, tail(body, 300))
	}

	code, body = h.get("/")
	if code != 200 || !strings.Contains(body, "Kernpad 测试") {
		t.Fatalf("home: %d %s", code, tail(body, 300))
	}
	if !strings.Contains(body, "为什么选择自托管") {
		t.Fatalf("sample posts missing on home page")
	}

	// login through the API
	code, body = h.postJSON("/api/v1/auth/login", map[string]string{"username": "admin", "password": "Kernpad@2026"})
	if code != 200 {
		t.Fatalf("login: %d %s", code, tail(body, 300))
	}

	// create a post, then publish it
	code, body = h.postJSON("/api/v1/content", map[string]any{
		"type": "post", "title": "API 创建的文章", "content_raw": "# 你好\n\n这是通过 API 创建的内容。",
		"status": "draft",
	})
	if code != 201 {
		t.Fatalf("create: %d %s", code, tail(body, 300))
	}
	var created struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	_ = json.Unmarshal([]byte(body), &created)
	if created.ID == "" {
		t.Fatalf("create response missing id: %s", tail(body, 300))
	}
	code, body = h.postJSON("/api/v1/content/"+created.ID+"/publish", map[string]any{})
	if code != 200 {
		t.Fatalf("publish: %d %s", code, tail(body, 300))
	}
	code, body = h.get("/posts/" + created.Slug)
	if code != 200 || !strings.Contains(body, "API 创建的文章") {
		t.Fatalf("post page: %d %s", code, tail(body, 400))
	}

	code, body = h.get("/search?q=API")
	if code != 200 || !strings.Contains(body, "API 创建的文章") {
		t.Fatalf("search: %d %s", code, tail(body, 300))
	}
	code, body = h.get("/feed.xml")
	if code != 200 || !strings.Contains(body, "API 创建的文章") {
		t.Fatalf("feed: %d %s", code, tail(body, 200))
	}
	code, body = h.get("/sitemap.xml")
	if code != 200 || !strings.Contains(body, "/posts/"+created.Slug) {
		t.Fatalf("sitemap: %d", code)
	}
	code, _ = h.get("/admin")
	if code != 200 {
		t.Fatalf("admin spa: %d", code)
	}
	code, body = h.get("/api/v1/dashboard")
	if code != 200 || !strings.Contains(body, `"counts"`) {
		t.Fatalf("dashboard: %d %s", code, tail(body, 300))
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
