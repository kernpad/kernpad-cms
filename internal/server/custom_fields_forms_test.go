package server_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestCustomFieldsAndForms(t *testing.T) {
	h := newHarness(t)
	code, _ := h.get("/install")
	if code != 200 {
		t.Fatalf("install page: %d", code)
	}
	code, body := h.postForm("/install", url.Values{
		"site_title": {"V7 测试"}, "username": {"admin"},
		"email": {"admin@example.com"}, "password": {"Kernpad@2026"},
	})
	if code != 303 {
		// install form may require csrf token in some builds
		code2, body2 := h.postForm("/install", url.Values{
			"site_title": {"V7 测试"}, "username": {"admin"},
			"email": {"admin@example.com"}, "password": {"Kernpad@2026"}, "csrf": {h.csrf()},
		})
		if code2 != 303 {
			t.Fatalf("install failed: %d/%d %s %s", code, code2, tail(body, 120), tail(body2, 120))
		}
	}
	code, body = h.postJSON("/api/v1/auth/login", map[string]string{"username": "admin", "password": "Kernpad@2026"})
	if code != 200 {
		t.Fatalf("login: %d %s", code, tail(body, 200))
	}
	code, body = h.postJSON("/api/v1/content-types", map[string]any{
		"slug": "sampleProject", "name": "V7 项目",
		"fields": []map[string]any{{"key": "client", "label": "客户", "type": "text"}},
	})
	if code != 200 && code != 201 {
		t.Fatalf("content-type: %d %s", code, tail(body, 200))
	}
	code, body = h.postJSON("/api/v1/content", map[string]any{
		"type": "post", "title": "V7 字段测试", "slug": "v7-slug", "content_raw": "正文内容",
		"status": "published", "custom_type": "sampleProject",
		"custom_fields": map[string]any{"client": "ACME"},
	})
	if code != 201 {
		t.Fatalf("create post: %d %s", code, tail(body, 200))
	}
	code, body = h.get("/posts/v7-slug")
	if code != 200 || !strings.Contains(body, "客户") || !strings.Contains(body, "ACME") {
		t.Fatalf("post fields missing: %d len=%d hasMore=%v", code, len(body), strings.Contains(body, "更多信息"))
	}

	// public form with captcha
	code, body = h.postJSON("/api/v1/forms", map[string]any{
		"slug": "sampleForm", "name": "V7 联系表单",
		"fields":       []map[string]any{{"key": "name", "label": "姓名", "type": "text", "required": true}},
		"success_text": "已收到", "enabled": true,
	})
	if code != 200 && code != 201 {
		t.Fatalf("form create: %d %s", code, tail(body, 200))
	}
	code, body = h.get("/forms/sampleForm")
	if code != 200 || !strings.Contains(body, "kp-cap-id") {
		t.Fatalf("form page missing captcha: %d %s", code, tail(body, 200))
	}
	// extract hidden captcha id
	i := strings.Index(body, `id="kp-cap-id" value="`)
	if i < 0 {
		t.Fatalf("captcha id not found")
	}
	rest := body[i+len(`id="kp-cap-id" value="`):]
	j := strings.Index(rest, `"`)
	cid := rest[:j]
	// submit without captcha should be rejected
	code, body = h.postJSON("/api/v1/forms/sampleForm/submit", map[string]any{"name": "张三"})
	if code != 400 {
		t.Fatalf("submit without captcha: %d %s", code, tail(body, 120))
	}
	_ = cid
	_ = json.Valid(nil)
}
