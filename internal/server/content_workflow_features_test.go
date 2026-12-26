package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kernpad/internal/model"
)

func newWorkflowAdmin(t *testing.T, s *Server) *model.User {
	t.Helper()
	u := &model.User{Username: "root", Email: "root@test.local", Role: model.RoleSuperAdmin, Status: "active"}
	if err := s.Store.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestContentBulkSEOAddTagsLockAndEmptyTrash(t *testing.T) {
	s, _ := workflowFixture(t)
	ctx := context.Background()
	admin := newWorkflowAdmin(t, s)
	tag := &model.Taxonomy{Kind: "tag", Name: "批量标签", Slug: "bulk-tag"}
	if err := s.Store.CreateTaxonomy(ctx, tag); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, title := range []string{"批量一", "批量二"} {
		c := &model.Content{Type: "post", Title: title, ContentRaw: "正文", Status: model.ContentPublished, AuthorID: admin.ID}
		if err := s.Store.CreateContent(ctx, c); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	bulk := func(payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/content/bulk", strings.NewReader(payload))
		req = withRoute(req, "", admin)
		rec := httptest.NewRecorder()
		s.apiContentBulk(rec, req)
		return rec
	}
	body, _ := json.Marshal(map[string]any{"ids": ids, "action": "add_tags", "tag_ids": []string{tag.ID}})
	if rec := bulk(string(body)); rec.Code != http.StatusOK {
		t.Fatalf("add tags: %d %s", rec.Code, rec.Body.String())
	}
	if rec := bulk(`{"ids":["` + ids[0] + `","` + ids[1] + `"],"action":"set_seo","seo_title":"批量标题","seo_description":"批量描述"}`); rec.Code != http.StatusOK {
		t.Fatalf("set seo: %d %s", rec.Code, rec.Body.String())
	}
	for _, id := range ids {
		c, err := s.Store.ContentByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if c.SEOTitle != "批量标题" || c.SEODescription != "批量描述" {
			t.Fatalf("seo not applied: %+v", c)
		}
		if len(c.Tags) != 1 || c.Tags[0].ID != tag.ID {
			t.Fatalf("tag not applied: %+v", c.Tags)
		}
	}
	other := &model.User{Username: "other", Email: "other@test.local", Role: model.RoleEditor, Status: "active"}
	if err := s.Store.CreateUser(ctx, other); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Store.AcquireContentLock(ctx, ids[0], other.ID, "其他编辑", 10*time.Minute); err != nil || !ok {
		t.Fatalf("acquire lock: %v %v", ok, err)
	}
	rec := bulk(`{"ids":["` + ids[0] + `"],"action":"set_seo","seo_title":"应被拒绝"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed"`) || strings.Contains(rec.Body.String(), `"affected":1`) {
		t.Fatalf("locked content should fail: %d %s", rec.Code, rec.Body.String())
	}
	_ = s.Store.ReleaseContentLock(ctx, ids[0], other.ID)
	if rec := bulk(`{"ids":["` + ids[0] + `"],"action":"trash"}`); rec.Code != http.StatusOK {
		t.Fatalf("trash: %d %s", rec.Code, rec.Body.String())
	}
	rec = bulk(`{"ids":[],"action":"empty_trash"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"affected":1`) {
		t.Fatalf("empty trash: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.Store.ContentByID(ctx, ids[0]); err == nil {
		t.Fatal("trashed content should be purged")
	}
}

func TestContentAIBatchCoverAndNotConfigured(t *testing.T) {
	s, _ := workflowFixture(t)
	s.Cfg.MediaDir = t.TempDir()
	ctx := context.Background()
	admin := newWorkflowAdmin(t, s)
	c := &model.Content{Type: "post", Title: "AI 封面测试", ContentRaw: "人工智能与内容", Status: model.ContentPublished, AuthorID: admin.ID}
	if err := s.Store.CreateContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/content/ai-batch", strings.NewReader(`{"ids":["`+c.ID+`"],"action":"cover"}`))
	req = withRoute(req, "", admin)
	rec := httptest.NewRecorder()
	s.apiContentAIBatch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cover batch: %d %s", rec.Code, rec.Body.String())
	}
	got, err := s.Store.ContentByID(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CoverMediaID == "" || s.Store.MediaURL(ctx, got.CoverMediaID) == "" {
		t.Fatalf("cover not set: %+v", got)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/content/ai-batch", strings.NewReader(`{"ids":["`+c.ID+`"],"action":"summary"}`))
	req = withRoute(req, "", admin)
	rec = httptest.NewRecorder()
	s.apiContentAIBatch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("built-in AI fallback should succeed without a key: %d %s", rec.Code, rec.Body.String())
	}
	got, _ = s.Store.ContentByID(ctx, c.ID)
	if strings.TrimSpace(got.Excerpt) == "" {
		t.Fatal("built-in AI should fill the summary")
	}
	// Explicitly disabling the local fallback must keep the old clear error.
	_ = s.Store.SetSettings(ctx, map[string]string{"ai.local_fallback": "0"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/content/ai-batch", strings.NewReader(`{"ids":["`+c.ID+`"],"action":"summary"}`))
	req = withRoute(req, "", admin)
	rec = httptest.NewRecorder()
	s.apiContentAIBatch(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ai_not_configured") {
		t.Fatalf("disabled AI should fail cleanly: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowMultiLevelAssignedApprover(t *testing.T) {
	s, author := workflowFixture(t)
	ctx := context.Background()
	ed2, err := s.Store.UserByUsername(ctx, "ed2")
	if err != nil {
		t.Fatal(err)
	}
	other := &model.User{Username: "ed3", Email: "e3@test.local", Role: model.RoleEditor, Status: "active"}
	if err := s.Store.CreateUser(ctx, other); err != nil {
		t.Fatal(err)
	}
	steps := `[{"name":"一审","roles":["editor"],"sla_hours":1},{"name":"终审","approver_ids":["` + ed2.ID + `"],"sla_hours":2}]`
	if err := s.Store.SetSettings(ctx, map[string]string{"workflow.enabled": "1", "workflow.steps": steps}); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"post","title":"多级审核","content_raw":"正文","status":"published"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/content", strings.NewReader(body))
	req = withRoute(req, "", author)
	rec := httptest.NewRecorder()
	s.apiContentCreate(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created model.Content
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	approve := func(u *model.User) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/content/x/approve", strings.NewReader(`{"note":"ok"}`))
		r = withRoute(r, created.ID, u)
		w := httptest.NewRecorder()
		s.apiContentApprove(w, r)
		return w
	}
	if rec := approve(other); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pending":true`) || !strings.Contains(rec.Body.String(), "二审") && !strings.Contains(rec.Body.String(), "终审") {
		t.Fatalf("first stage: %d %s", rec.Code, rec.Body.String())
	}
	if rec := approve(other); rec.Code != http.StatusForbidden {
		t.Fatalf("unassigned second stage: %d %s", rec.Code, rec.Body.String())
	}
	if rec := approve(ed2); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"published"`) {
		t.Fatalf("final stage: %d %s", rec.Code, rec.Body.String())
	}
}
