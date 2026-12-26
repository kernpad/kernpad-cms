package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestNotesPreviewAndAIJobs covers collaboration notes, configurable
// preview-link expiry, and the asynchronous AI batch queue.
func TestNotesPreviewAndAIJobs(t *testing.T) {
	h := newHarness(t)
	if code, _ := h.get("/install"); code != 200 {
		t.Fatalf("install page: %d", code)
	}
	code, body := h.postForm("/install", url.Values{
		"site_title": {"Kernpad V23"}, "username": {"admin"},
		"email": {"admin@example.com"}, "password": {"Kernpad@2026"}, "sample": {"1"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("install failed: %d %s", code, tail(body, 200))
	}
	code, body = h.postJSON("/api/v1/auth/login", map[string]string{"username": "admin", "password": "Kernpad@2026"})
	if code != 200 {
		t.Fatalf("login: %d %s", code, tail(body, 200))
	}
	code, body = h.postJSON("/api/v1/content", map[string]any{
		"type": "post", "title": "V23 测试文章", "content_raw": "正文", "status": "draft",
	})
	if code != 201 {
		t.Fatalf("create content: %d %s", code, tail(body, 200))
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &created)

	// Preview link accepts a custom TTL (days) and clamps to 90 days.
	code, body = h.postJSON("/api/v1/content/"+created.ID+"/preview-link", map[string]any{"days": 12})
	if code != 200 {
		t.Fatalf("preview link: %d %s", code, tail(body, 200))
	}
	var link map[string]any
	_ = json.Unmarshal([]byte(body), &link)
	if int(link["expires_in_days"].(float64)) != 12 || !strings.Contains(link["url"].(string), "preview=") {
		t.Fatalf("preview payload unexpected: %s", body)
	}
	code, body = h.postJSON("/api/v1/content/"+created.ID+"/preview-link", map[string]any{"days": 200})
	if code != 200 {
		t.Fatalf("preview clamp: %d %s", code, tail(body, 200))
	}
	_ = json.Unmarshal([]byte(body), &link)
	if int(link["expires_in_days"].(float64)) != 90 {
		t.Fatalf("preview days should clamp to 90: %s", body)
	}

	// Collaboration notes: create, list, delete.
	code, body = h.postJSON("/api/v1/content/"+created.ID+"/notes", map[string]any{"body": "建议把第一段缩短 @admin"})
	if code != 201 {
		t.Fatalf("create note: %d %s", code, tail(body, 200))
	}
	var note struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &note)
	code, body = h.get("/api/v1/content/" + created.ID + "/notes")
	if code != 200 || !strings.Contains(body, "建议把第一段缩短") {
		t.Fatalf("list notes: %d %s", code, tail(body, 200))
	}
	code, body = h.postJSON("/api/v1/content/"+created.ID+"/notes", map[string]any{"body": ""})
	if code != 400 {
		t.Fatalf("empty note should fail: %d %s", code, body)
	}
	req, _ := http.NewRequest(http.MethodDelete, h.ts.URL+"/api/v1/content/notes/"+note.ID, nil)
	req.Header.Set("X-CSRF-Token", h.csrf())
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("delete note: %d", resp.StatusCode)
	}

	// AI batch: invalid action rejected; cover action accepted into queue;
	// list exposes jobs and budget.
	code, body = h.postJSON("/api/v1/content/ai-jobs", map[string]any{"ids": []string{created.ID}, "action": "bogus"})
	if code != 400 {
		t.Fatalf("invalid action should fail: %d %s", code, body)
	}
	code, body = h.postJSON("/api/v1/content/ai-jobs", map[string]any{"ids": []string{created.ID}, "action": "cover"})
	if code != http.StatusAccepted {
		t.Fatalf("create ai job: %d %s", code, tail(body, 200))
	}
	code, body = h.get("/api/v1/content/ai-jobs")
	if code != 200 {
		t.Fatalf("list ai jobs: %d %s", code, tail(body, 200))
	}
	var jobs struct {
		Items  []map[string]any `json:"items"`
		Budget map[string]int   `json:"budget"`
	}
	_ = json.Unmarshal([]byte(body), &jobs)
	if len(jobs.Items) == 0 || jobs.Budget == nil {
		t.Fatalf("expected job list and budget: %s", body)
	}
	// Monthly budget must count pending/running jobs as well, otherwise
	// concurrent requests could bypass the limit while the first job is queued.
	code, body = h.putJSON("/api/v1/settings", map[string]any{"settings": map[string]any{"ai.budget_items": "1"}})
	if code != 200 {
		t.Fatalf("set ai budget: %d %s", code, tail(body, 200))
	}
	code, body = h.postJSON("/api/v1/content/ai-jobs", map[string]any{"ids": []string{created.ID}, "action": "cover"})
	if code != http.StatusTooManyRequests {
		t.Fatalf("ai budget should reject second job: %d %s", code, tail(body, 200))
	}
}
