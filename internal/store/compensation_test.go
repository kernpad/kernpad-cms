package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
	"kernpad/internal/store"
)

func TestCompensationQueueLifecycle(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "comp.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)

	id, err := st.EnqueueCompensation(ctx, "storage.delete", `{"key":"a"}`)
	if err != nil || id == "" {
		t.Fatalf("enqueue: %v id=%q", err, id)
	}
	dup, err := st.EnqueueCompensation(ctx, "storage.delete", `{"key":"a"}`)
	if err != nil || dup != id {
		t.Fatalf("dedupe: got %q want %q err=%v", dup, id, err)
	}
	claimed, err := st.ClaimCompensation(ctx, 5, time.Minute)
	if err != nil || len(claimed) != 1 || claimed[0].ID != id || claimed[0].Status != "running" {
		t.Fatalf("claim: %+v err=%v", claimed, err)
	}
	if err := st.FinishCompensation(ctx, id, context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListCompensation(ctx, "", 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %+v err=%v", items, err)
	}
	if items[0].Status != "pending" || items[0].Attempts != 1 || items[0].LastError == "" {
		t.Fatalf("retry state: %+v", items[0])
	}
	if _, err := st.ClaimCompensation(ctx, 5, time.Minute); err != nil {
		t.Fatal(err)
	}
	// second claim should not be due yet because backoff is 1 minute
	tooSoon, _ := st.ClaimCompensation(ctx, 5, time.Minute)
	if len(tooSoon) != 0 {
		t.Fatalf("claimed before backoff: %+v", tooSoon)
	}
	if err := st.FinishCompensation(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	done, _ := st.ListCompensation(ctx, "done", 10)
	if len(done) != 1 || done[0].Status != "done" {
		t.Fatalf("done: %+v", done)
	}
}
