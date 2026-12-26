package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kernpad/internal/ai"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func makeTestAdmin(t *testing.T, s *Server, username, role string) *model.User {
	t.Helper()
	u := &model.User{Username: username, Email: username + "@test.local", Role: role, Status: "active"}
	if err := s.Store.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestAIPromptsUsageAndStatus(t *testing.T) {
	s, admin := newFeatureFixture(t)
	ctx := context.Background()

	rec := httptest.NewRecorder()
	s.apiAIPromptList(rec, withRoute(httptest.NewRequest(http.MethodGet, "/api/v1/ai/prompts", nil), "", admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("list prompts: %d %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []aiPrompt `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != len(builtinAIPrompts) {
		t.Fatalf("expected %d builtin prompts, got %d", len(builtinAIPrompts), len(list.Items))
	}

	save := httptest.NewRequest(http.MethodPost, "/api/v1/ai/prompts", strings.NewReader(`{"name":"自定义摘要","scene":"summary","system_prompt":"系统 {{title}}","user_prompt":"用户 {{content}}"}`))
	save = withRoute(save, "", admin)
	rec = httptest.NewRecorder()
	s.apiAIPromptSave(rec, save)
	if rec.Code != http.StatusOK {
		t.Fatalf("save prompt: %d %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		Item aiPrompt `json:"item"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Item.ID == "" || saved.Item.Builtin {
		t.Fatalf("unexpected saved prompt: %+v", saved.Item)
	}

	builtin := httptest.NewRequest(http.MethodDelete, "/api/v1/ai/prompts/builtin-summary", nil)
	builtin = withRoute(builtin, "builtin-summary", admin)
	rec = httptest.NewRecorder()
	s.apiAIPromptDelete(rec, builtin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("builtin prompt delete should be rejected: %d %s", rec.Code, rec.Body.String())
	}

	custom := httptest.NewRequest(http.MethodDelete, "/api/v1/ai/prompts/"+saved.Item.ID, nil)
	custom = withRoute(custom, saved.Item.ID, admin)
	rec = httptest.NewRecorder()
	s.apiAIPromptDelete(rec, custom)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete custom prompt: %d %s", rec.Code, rec.Body.String())
	}

	s.recordAIUsage(ctx, admin.ID, "summary", ai.LocalModel, "提示词", "生成结果", "test")
	rec = httptest.NewRecorder()
	s.apiAIUsage(rec, withRoute(httptest.NewRequest(http.MethodGet, "/api/v1/ai/usage?days=30", nil), "", admin))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"calls":1`) {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.apiAIStatus(rec, withRoute(httptest.NewRequest(http.MethodGet, "/api/v1/ai/status", nil), "", admin))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"month_calls":1`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAIPromptsRefreshBuiltinsKeepsCustom(t *testing.T) {
	s, _ := newFeatureFixture(t)
	ctx := context.Background()
	// Simulate an installation seeded by an older version: the old built-in
	// prompt text, no continue template, and one user-defined template.
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_ai_prompts`); err != nil {
		t.Fatal(err)
	}
	old := "2020-01-01T00:00:00Z"
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO kp_ai_prompts (id,name,scene,system_prompt,user_prompt,builtin,updated_at) VALUES (?,?,?,?,?,?,?)`,
		"builtin-summary", "旧摘要", "summary", "旧的系统提示词", "旧的用户提示词", 1, old); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO kp_ai_prompts (id,name,scene,system_prompt,user_prompt,builtin,updated_at) VALUES (?,?,?,?,?,?,?)`,
		"aip_custom", "我的模板", "summary", "自定义系统", "自定义用户 {{content}}", 0, old); err != nil {
		t.Fatal(err)
	}

	s.ensureAIPrompts(ctx)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_ai_prompts`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != len(builtinAIPrompts)+1 {
		t.Fatalf("expected %d builtin + 1 custom prompts, got %d", len(builtinAIPrompts), total)
	}
	for _, want := range builtinAIPrompts {
		p, err := s.aiLoadPrompt(ctx, want.ID)
		if err != nil {
			t.Fatalf("builtin %s missing after refresh: %v", want.ID, err)
		}
		if !p.Builtin || p.SystemPrompt != want.SystemPrompt || p.UserPrompt != want.UserPrompt || p.Name != want.Name || p.Scene != want.Scene {
			t.Fatalf("builtin %s was not refreshed: %+v", want.ID, p)
		}
	}
	custom, err := s.aiLoadPrompt(ctx, "aip_custom")
	if err != nil {
		t.Fatal(err)
	}
	if custom.Builtin || custom.SystemPrompt != "自定义系统" || custom.UserPrompt != "自定义用户 {{content}}" || custom.UpdatedAt != old {
		t.Fatalf("custom prompt must stay untouched: %+v", custom)
	}
	// A second pass with unchanged built-ins must not write again.
	if _, err := s.DB.ExecContext(ctx, `UPDATE kp_ai_prompts SET updated_at=? WHERE id=?`, old, "builtin-summary"); err != nil {
		t.Fatal(err)
	}
	s.ensureAIPrompts(ctx)
	again, err := s.aiLoadPrompt(ctx, "builtin-summary")
	if err != nil {
		t.Fatal(err)
	}
	if again.UpdatedAt != old {
		t.Fatalf("unchanged builtin prompt was rewritten: updated_at=%s", again.UpdatedAt)
	}
}

func TestPITRJournalReplayAndHotRestore(t *testing.T) {
	s, admin := newFeatureFixture(t)
	ctx := context.Background()
	if err := s.installPITRJournal(ctx); err != nil {
		t.Fatal(err)
	}
	var triggers int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name LIKE 'kp_pitr_tr_%'`).Scan(&triggers); err != nil {
		t.Fatal(err)
	}
	if triggers != 0 {
		t.Fatalf("WAL PITR must not install row triggers, found %d", triggers)
	}
	if err := s.Store.SetSettings(ctx, map[string]string{"site.title": "快照前"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.runPITRSecondSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if err := s.Store.SetSettings(ctx, map[string]string{"site.title": "日志回放后"}); err != nil {
		t.Fatal(err)
	}
	if err := s.capturePITRWAL(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	target := time.Now()
	// WAL frames carry no per-transaction timestamp: commits are stamped when
	// the archiver captures them. Keep the post-target write after the target
	// millisecond so the restore boundary is unambiguous.
	time.Sleep(15 * time.Millisecond)
	if err := s.Store.SetSettings(ctx, map[string]string{"site.title": "目标时刻之后"}); err != nil {
		t.Fatal(err)
	}
	if err := s.capturePITRWAL(ctx); err != nil {
		t.Fatal(err)
	}
	stats := s.pitrJournalStats(ctx)
	if rows, _ := stats["rows"].(int); rows == 0 {
		t.Fatalf("expected journal rows, got %+v", stats)
	}
	if mode, _ := stats["mode"].(string); mode != "wal" {
		t.Fatalf("expected native WAL mode, got %+v", stats)
	}
	if frames, _ := stats["wal_frames"].(int); frames == 0 {
		t.Fatalf("expected archived WAL frames, got %+v", stats)
	}
	reqBody, _ := json.Marshal(map[string]any{"target_ms": target.UnixMilli(), "confirm": true})
	req := withRoute(httptest.NewRequest(http.MethodPost, "/api/v1/ops/pitr/journal/restore", strings.NewReader(string(reqBody))), "", admin)
	rec := httptest.NewRecorder()
	s.apiPITRJournalRestore(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("journal restore: %d %s", rec.Code, rec.Body.String())
	}
	if got := s.Store.Settings(ctx)["site.title"]; got != "日志回放后" {
		t.Fatalf("journal replay not applied: %q (body=%s)", got, rec.Body.String())
	}
}

func TestSmartReviewRoutingAndReaderBatch(t *testing.T) {
	s, admin := newFeatureFixture(t)
	ctx := context.Background()
	reviewer := makeTestAdmin(t, s, "reviewer", model.RoleEditor)
	if err := s.Store.SetSettings(ctx, map[string]string{
		"workflow.auto_route": "1", "workflow.sensitive_words": "敏感词", "workflow.enabled": "1",
	}); err != nil {
		t.Fatal(err)
	}
	c := &model.Content{Type: "post", Title: "含敏感词的文章", ContentRaw: "正文", Status: model.ContentDraft, AuthorID: admin.ID}
	if err := s.Store.CreateContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.beginReview(ctx, admin, c, "请审核"); err != nil {
		t.Fatal(err)
	}
	it, err := s.Store.ReviewByContentID(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if it.AssignedTo != reviewer.ID {
		t.Fatalf("expected auto routing to %s, got %q", reviewer.ID, it.AssignedTo)
	}
	smart := s.smartReviewItems(ctx, []store.ReviewItem{*it})
	if len(smart) != 1 || smart[0].Priority < 30 || !strings.Contains(smart[0].PriorityReason, "敏感词") {
		t.Fatalf("unexpected smart review: %+v", smart)
	}

	r1, err := s.Store.CreateReader(ctx, "one@test.local", "读者一", "")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := s.Store.CreateReader(ctx, "two@test.local", "读者二", "")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"ids":["` + r1.ID + `","` + r2.ID + `"],"plan":"member","extend_days":30}`
	rec := httptest.NewRecorder()
	s.apiReaderBatch(rec, withRoute(httptest.NewRequest(http.MethodPost, "/api/v1/readers/batch", strings.NewReader(body)), "", admin))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"affected":2`) {
		t.Fatalf("reader batch: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := s.Store.ReaderByID(ctx, r1.ID)
	if got.Plan != "member" || got.PlanExpires == nil {
		t.Fatalf("reader plan not updated: %+v", got)
	}
}
