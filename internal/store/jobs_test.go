package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
	"kernpad/internal/store"
)

func TestJobLifecycle(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "jobs.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)

	job, err := st.CreateJob(ctx, "search.reindex", map[string]any{"why": "test"}, time.Now().Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "pending" {
		t.Fatalf("status = %q", job.Status)
	}
	claimed, err := st.ClaimJobs(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0].ID != job.ID {
		t.Fatalf("claimed = %+v", claimed)
	}
	if err := st.FinishJob(ctx, job.ID, nil); err != nil {
		t.Fatal(err)
	}
	got, err := st.JobByID(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "done" || got.Attempts != 1 {
		t.Fatalf("after finish: %+v", got)
	}
	if err := st.RunJobNow(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = st.JobByID(ctx, job.ID)
	if got.Status != "pending" {
		t.Fatalf("run now status = %q", got.Status)
	}
	if err := st.DeleteJob(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.JobByID(ctx, job.ID); err == nil {
		t.Fatal("expected not found after delete")
	}
}
