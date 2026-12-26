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

	"github.com/go-chi/chi/v5"

	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func replyFixture(t *testing.T) (*Server, *model.User, *model.Comment) {
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "e.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	st := store.New(database)
	s := &Server{Store: st, Logger: slog.Default(), Cfg: &config.Config{}}
	ctx := context.Background()
	u := &model.User{Username: "admin", Email: "a@test.local", Role: model.RoleSuperAdmin, Status: "active"}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	post := &model.Content{Type: "post", Title: "T", Slug: "t", Status: "published", ContentRaw: "x", AuthorID: u.ID}
	if err := st.CreateContent(ctx, post); err != nil {
		t.Fatal(err)
	}
	reply := &model.Comment{ContentID: post.ID, ParentID: "parent-1", Author: "admin", Email: "a@test.local",
		Body: "old body", Status: "approved"}
	if err := st.CreateComment(ctx, reply); err != nil {
		t.Fatal(err)
	}
	return s, u, reply
}

func withRoute(req *http.Request, id string, u *model.User) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	c := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	c = context.WithValue(c, ctxUser, u)
	return req.WithContext(c)
}

func TestReplyEditAndWithdraw(t *testing.T) {
	s, u, reply := replyFixture(t)

	req := withRoute(httptest.NewRequest(http.MethodPut, "/api/v1/comments/"+reply.ID+"/reply",
		strings.NewReader(`{"body":"new body"}`)), reply.ID, u)
	rec := httptest.NewRecorder()
	s.apiCommentReplyUpdate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := s.Store.CommentByID(context.Background(), reply.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != "new body" {
		t.Fatalf("body=%q", got.Body)
	}

	// a reply that is not ours is forbidden for non-super admins
	other := &model.User{Username: "editor", Role: model.RoleEditor, Status: "active"}
	req2 := withRoute(httptest.NewRequest(http.MethodPut, "/api/v1/comments/"+reply.ID+"/reply",
		strings.NewReader(`{"body":"hijack"}`)), reply.ID, other)
	rec2 := httptest.NewRecorder()
	s.apiCommentReplyUpdate(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec2.Code)
	}

	req3 := withRoute(httptest.NewRequest(http.MethodPost, "/api/v1/comments/"+reply.ID+"/withdraw", nil), reply.ID, u)
	rec3 := httptest.NewRecorder()
	s.apiCommentWithdraw(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("withdraw status=%d body=%s", rec3.Code, rec3.Body.String())
	}
	got, _ = s.Store.CommentByID(context.Background(), reply.ID)
	if got.Status != "trash" {
		t.Fatalf("status=%q", got.Status)
	}

	items, total, err := s.Store.ListReplies(context.Background(), 1, 30)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("replies total=%d len=%d err=%v", total, len(items), err)
	}
}

func TestStorageGuideLocal(t *testing.T) {
	s, _, _ := replyFixture(t)
	s.Cfg.BaseURL = "https://blog.example.com"
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ops/storage/guide", nil)
	rec := httptest.NewRecorder()
	s.apiStorageGuide(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var out struct {
		Mode   string   `json:"mode"`
		Origin string   `json:"origin"`
		Notes  []string `json:"notes"`
		Nginx  string   `json:"nginx"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Mode != "local" || out.Origin != "https://blog.example.com" || len(out.Notes) == 0 || out.Nginx == "" {
		t.Fatalf("unexpected guide: %+v", out)
	}
}
