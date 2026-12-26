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
	"kernpad/internal/storage"
	"kernpad/internal/store"
)

func TestMediaURLForLocalAndPrivate(t *testing.T) {
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "m.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)
	ctx := context.Background()
	m := &model.Media{Path: "2026/01/x.png", Name: "x.png"}
	if err := st.CreateMedia(ctx, m); err != nil {
		t.Fatal(err)
	}
	if got := st.MediaURLFor(ctx, m.ID, ".webp"); got != "/media/2026/01/x.png?f=webp" {
		t.Fatalf("local webp url = %q", got)
	}
	if got := st.MediaURLFor(ctx, m.ID, ".thumb.jpg"); got != "/media/2026/01/x.png?f=thumb" {
		t.Fatalf("local thumb url = %q", got)
	}
	st.MediaBaseURL = "/media/proxy"
	if got := st.MediaURLFor(ctx, m.ID, ".webp"); got != "/media/proxy/2026/01/x.png.webp" {
		t.Fatalf("proxy webp url = %q", got)
	}
}

func TestStorageBaseURL(t *testing.T) {
	pub := storage.Config{Driver: "s3", PublicBase: "https://cdn.example.com/"}
	if got := pub.BaseURL(); got != "https://cdn.example.com" {
		t.Fatalf("public base = %q", got)
	}
	priv := storage.Config{Driver: "s3", Private: true, PublicBase: "https://cdn.example.com"}
	if got := priv.BaseURL(); got != "/media/proxy" {
		t.Fatalf("private base = %q", got)
	}
}

func TestCommentReplyPublishes(t *testing.T) {
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "r.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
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
	parent := &model.Comment{ContentID: post.ID, Author: "访客", Email: "v@test.local", Body: "原文", Status: "approved"}
	if err := st.CreateComment(ctx, parent); err != nil {
		t.Fatal(err)
	}

	body := `{"body":"谢谢你的留言"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/comments/"+parent.ID+"/reply", strings.NewReader(body))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", parent.ID)
	c := req.Context()
	c = context.WithValue(c, chi.RouteCtxKey, rctx)
	c = context.WithValue(c, ctxUser, u)
	req = req.WithContext(c)
	rec := httptest.NewRecorder()
	s.apiCommentReply(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Comment model.Comment `json:"comment"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Comment.Status != "approved" || out.Comment.ParentID != parent.ID || out.Comment.Body != "谢谢你的留言" {
		t.Fatalf("unexpected reply: %+v", out.Comment)
	}
	if out.Comment.Author != "admin" {
		t.Fatalf("author = %q", out.Comment.Author)
	}
}
