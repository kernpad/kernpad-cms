package storage

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestListAndRetention(t *testing.T) {
	var mu sync.Mutex
	deleted := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("list-type") != "2" {
				http.Error(w, "bad list", 400)
				return
			}
			now := time.Now().UTC()
			fmt.Fprintf(w, `<?xml version="1.0"?><ListBucketResult>
<Contents><Key>backups/kernpad/a.db</Key><Size>10</Size><LastModified>%s</LastModified></Contents>
<Contents><Key>backups/kernpad/b.db</Key><Size>20</Size><LastModified>%s</LastModified></Contents>
<Contents><Key>backups/kernpad/c.db</Key><Size>30</Size><LastModified>%s</LastModified></Contents>
</ListBucketResult>`, now.Add(-3*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour).Format(time.RFC3339), now.Add(-1*time.Hour).Format(time.RFC3339))
		case http.MethodDelete:
			key := strings.TrimPrefix(r.URL.Path, "/bucket/")
			deleted[key] = true
			w.WriteHeader(204)
		default:
			http.Error(w, "method", 405)
		}
	}))
	defer srv.Close()

	cfg := Config{
		Driver: "s3", Endpoint: srv.URL, Bucket: "bucket",
		AccessKey: "ak", SecretKey: "sk", Region: "us-east-1", ForcePathStyle: true, Private: true,
	}
	objs, err := cfg.List(context.Background(), "backups/kernpad/")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(objs) != 3 {
		t.Fatalf("want 3 objects, got %d", len(objs))
	}
	removed, err := cfg.Retention(context.Background(), "backups/kernpad/", 2)
	if err != nil {
		t.Fatalf("retention: %v", err)
	}
	if len(removed) != 1 || !strings.Contains(removed[0], "a.db") {
		t.Fatalf("want oldest removed, got %v", removed)
	}
	if !deleted["bucket/backups/kernpad/a.db"] && !deleted["backups/kernpad/a.db"] {
		t.Fatalf("delete not called: %v", deleted)
	}
}

func TestBackupKey(t *testing.T) {
	if got := BackupKey("", "x.db"); got != "backups/x.db" {
		t.Fatalf("empty prefix: %s", got)
	}
	if got := BackupKey("backups/kernpad/", "x.db"); got != "backups/kernpad/x.db" {
		t.Fatalf("prefix: %s", got)
	}
}
