package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
)

// Regression: CreateJob used to marshal the payload twice, so workers received
// a JSON string instead of an object.
func TestCreateJobPayloadRoundTrip(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "jobs-payload.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := New(database)

	job, err := st.CreateJob(ctx, "media.derive", map[string]any{"id": "abc"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		t.Fatalf("payload is not an object: %v (%q)", err, job.Payload)
	}
	if payload.ID != "abc" {
		t.Fatalf("id = %q", payload.ID)
	}
}
