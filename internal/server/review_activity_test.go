package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kernpad/internal/model"
)

func TestReviewBatchRejectAndActivity(t *testing.T) {
	s, author := workflowFixture(t)
	ctx := context.Background()
	editor, err := s.Store.UserByUsername(ctx, "ed2")
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, 2)
	for _, title := range []string{"Batch reject one", "Batch reject two"} {
		c := &model.Content{Type: "post", Title: title, Slug: strings.ToLower(strings.ReplaceAll(title, " ", "-")), ContentRaw: "body", Status: model.ContentDraft, AuthorID: author.ID}
		if err := s.Store.CreateContent(ctx, c); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.SetReview(ctx, c.ID, author.ID, "please review"); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}

	body := `{"ids":["` + ids[0] + `","` + ids[1] + `"],"note":"补充来源后再投"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/content/review/reject", strings.NewReader(body))
	req = withRoute(req, "", editor)
	rec := httptest.NewRecorder()
	s.apiReviewBatchReject(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch reject: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Rejected []string            `json:"rejected"`
		Failed   []map[string]string `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Rejected) != 2 || len(out.Failed) != 0 {
		t.Fatalf("expected 2 rejected, got %+v", out)
	}
	for _, id := range ids {
		c, err := s.Store.ContentByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if c.Status != model.ContentDraft {
			t.Fatalf("content %s should be draft, got %s", id, c.Status)
		}
		if s.Store.HasReview(ctx, id) {
			t.Fatalf("content %s should leave the queue", id)
		}
		revs, err := s.Store.ListRevisions(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(revs) == 0 || !strings.Contains(revs[0].ChangeSummary, "补充来源后再投") {
			t.Fatalf("revision note missing for %s: %+v", id, revs)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/review/activity", nil)
	req = withRoute(req, "", editor)
	rec = httptest.NewRecorder()
	s.apiReviewActivity(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", rec.Code, rec.Body.String())
	}
	var act struct {
		Items []model.Audit `json:"items"`
		Total int           `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &act); err != nil {
		t.Fatal(err)
	}
	if act.Total < 2 {
		t.Fatalf("expected at least 2 activity rows, got %d", act.Total)
	}
	for _, it := range act.Items {
		if it.Action != "content.reject" {
			t.Fatalf("unexpected action %q", it.Action)
		}
	}
}
