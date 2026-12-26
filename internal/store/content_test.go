package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// TestPublishDueFlipsScheduledContent guards the scheduler path: content left in
// "scheduled" with a due time must move to "published" when the worker ticks.
func TestPublishDueFlipsScheduledContent(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "test.db"), "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	st := store.New(database)

	author := &model.User{Username: "writer", Email: "writer@example.com", PasswordHash: "hash", DisplayName: "Writer", Role: "admin", Status: "active"}
	if err := st.CreateUser(ctx, author); err != nil {
		t.Fatalf("create user: %v", err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	c := &model.Content{
		Type: "post", Title: "定时", Slug: "due-test", Status: model.ContentScheduled,
		ScheduledAt: &past, AuthorID: author.ID,
	}
	if err := st.CreateContent(ctx, c); err != nil {
		t.Fatalf("create content: %v", err)
	}
	n, err := st.PublishDue(ctx)
	if err != nil {
		t.Fatalf("publish due: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 published row, got %d", n)
	}
	got, err := st.ContentBySlug(ctx, "post", "due-test")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got.Status != model.ContentPublished {
		t.Fatalf("status = %q, want published", got.Status)
	}
	if got.PublishedAt == nil {
		t.Fatalf("published_at not set")
	}
}
