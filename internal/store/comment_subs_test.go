package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"kernpad/internal/db"
	"kernpad/internal/store"
)

func TestCommentSubscriptionLifecycle(t *testing.T) {
	d, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "subs.db"), "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()
	st := store.New(d)
	ctx := context.Background()

	tok, err := st.SubscribeComment(ctx, "c1", "reader@example.com")
	if err != nil || tok == "" {
		t.Fatalf("subscribe: %v", err)
	}
	again, err := st.SubscribeComment(ctx, "c1", "READER@example.com")
	if err != nil || again != tok {
		t.Fatalf("repeat subscribe should reuse token: %q vs %q (%v)", again, tok, err)
	}
	subs, err := st.ListCommentSubscribers(ctx, "c1")
	if err != nil || len(subs) != 1 {
		t.Fatalf("list: %v %d", err, len(subs))
	}
	contentID, err := st.UnsubscribeComment(ctx, tok)
	if err != nil || contentID != "c1" {
		t.Fatalf("unsubscribe: %v %q", err, contentID)
	}
	if subs, _ := st.ListCommentSubscribers(ctx, "c1"); len(subs) != 0 {
		t.Fatalf("expected no subscribers after unsubscribe, got %d", len(subs))
	}
}
