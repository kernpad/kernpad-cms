package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func workflowFixture(t *testing.T) (*Server, *model.User) {
	t.Helper()
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "w.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	st := store.New(database)
	s := &Server{Store: st, Logger: slog.Default(), Cfg: &config.Config{}}
	ctx := context.Background()
	if err := st.SetSettings(ctx, map[string]string{"workflow.enabled": "1"}); err != nil {
		t.Fatal(err)
	}
	author := &model.User{Username: "writer", Email: "w@test.local", Role: model.RoleAuthor, Status: "active"}
	editor := &model.User{Username: "ed2", Email: "e2@test.local", Role: model.RoleEditor, Status: "active"}
	if err := st.CreateUser(ctx, editor); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, author); err != nil {
		t.Fatal(err)
	}
	return s, author
}

func TestWorkflowDowngradesPublish(t *testing.T) {
	s, author := workflowFixture(t)
	body := `{"type":"post","title":"待审核稿","content_raw":"正文","status":"published"}`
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
	if created.ReviewState != StatusPendingReview {
		t.Fatalf("expected pending_review, got %q", created.ReviewState)
	}

	admin := &model.User{Username: "root", Email: "r@test.local", Role: model.RoleSuperAdmin, Status: "active"}
	areq := httptest.NewRequest(http.MethodPost, "/api/v1/content/x/approve", nil)
	areq = withRoute(areq, created.ID, admin)
	arec := httptest.NewRecorder()
	s.apiContentApprove(arec, areq)
	if arec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", arec.Code, arec.Body.String())
	}
	got, err := s.Store.ContentByID(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.ContentPublished {
		t.Fatalf("expected published after approve, got %q", got.Status)
	}
}

func TestWorkflowOffKeepsPublish(t *testing.T) {
	s, _ := workflowFixture(t)
	author, err := s.Store.UserByUsername(context.Background(), "ed2")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetSettings(context.Background(), map[string]string{"workflow.enabled": "0"}); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"post","title":"直接发布","content_raw":"正文","status":"published"}`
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
	if created.Status != model.ContentPublished {
		t.Fatalf("expected published when workflow off, got %q", created.Status)
	}
}
