package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"kernpad/internal/model"
)

// TestMeiliHTTPAPIMethods guards against regressing to the old PUT-on-index
// calls. Meilisearch creates indexes with POST /indexes, adds documents with
// POST /indexes/{uid}/documents and deletes batches with a JSON array.
func TestMeiliHTTPAPIMethods(t *testing.T) {
	s, admin := newFeatureFixture(t)
	ctx := context.Background()
	var mu sync.Mutex
	created := false
	docs := map[string]bool{"stale-doc": true}
	settingsPatched := false
	var methods []string

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		methods = append(methods, r.Method+" "+r.URL.Path)
		path := r.URL.Path
		writeTask := func(uid int) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"taskUid": uid})
		}
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/tasks/"):
			_, _ = w.Write([]byte(`{"status":"succeeded"}`))
		case r.Method == http.MethodGet && path == "/health":
			_, _ = w.Write([]byte(`{"status":"available"}`))
		case r.Method == http.MethodGet && path == "/indexes/kernpad":
			if !created {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"code":"index_not_found","message":"not found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"uid":"kernpad","primaryKey":"id"}`))
		case r.Method == http.MethodPost && path == "/indexes":
			var body struct {
				UID        string `json:"uid"`
				PrimaryKey string `json:"primaryKey"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.UID != "kernpad" || body.PrimaryKey != "id" {
				t.Fatalf("unexpected create index body: %+v err=%v", body, err)
			}
			created = true
			writeTask(1)
		case r.Method == http.MethodPatch && path == "/indexes/kernpad/settings":
			created = true
			settingsPatched = true
			writeTask(2)
		case r.Method == http.MethodPost && path == "/indexes/kernpad/documents":
			var batch []map[string]any
			if err := json.NewDecoder(r.Body).Decode(&batch); err != nil || len(batch) == 0 {
				t.Fatalf("documents body should be a non-empty array: %v", err)
			}
			for _, d := range batch {
				if id, _ := d["id"].(string); id != "" {
					docs[id] = true
				}
			}
			writeTask(3)
		case r.Method == http.MethodGet && path == "/indexes/kernpad/documents":
			items := make([]map[string]any, 0, len(docs))
			for id := range docs {
				items = append(items, map[string]any{"id": id})
			}
			_, _ = json.Marshal(map[string]any{"results": items})
			_ = json.NewEncoder(w).Encode(map[string]any{"results": items})
		case r.Method == http.MethodPost && path == "/indexes/kernpad/documents/delete-batch":
			var ids []string
			if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
				t.Fatalf("delete-batch expects a JSON array: %v", err)
			}
			for _, id := range ids {
				delete(docs, id)
			}
			writeTask(4)
		case r.Method == http.MethodDelete && strings.HasPrefix(path, "/indexes/kernpad/documents/"):
			delete(docs, strings.TrimPrefix(path, "/indexes/kernpad/documents/"))
			writeTask(5)
		default:
			t.Fatalf("unexpected Meilisearch request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer fake.Close()

	if err := s.Store.SetSettings(ctx, map[string]string{
		"search.meili_host":  fake.URL,
		"search.meili_key":   "test-key",
		"search.meili_index": "kernpad",
		"search.meili_auto":  "1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.meiliEnsureIndex(ctx); err != nil {
		t.Fatalf("ensure index: %v", err)
	}
	if !created || !settingsPatched {
		t.Fatalf("index/settings were not created: created=%v settings=%v methods=%v", created, settingsPatched, methods)
	}
	c := &model.Content{Title: "Meili 测试", Slug: "meili-test", Type: "post", Status: model.ContentPublished,
		AuthorID: admin.ID, ContentRaw: "正文", Lang: "zh-CN"}
	if err := s.Store.CreateContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.meiliSyncContent(ctx, c); err != nil {
		t.Fatalf("sync content: %v", err)
	}
	if !docs[c.ID] {
		t.Fatalf("document was not added via POST: %v", docs)
	}
	n, err := s.meiliReindexAll(ctx)
	if err != nil || n != 1 {
		t.Fatalf("reindex: n=%d err=%v", n, err)
	}
	if docs["stale-doc"] {
		t.Fatalf("stale document should have been removed via delete-batch: %v", docs)
	}
	if err := s.meiliDeleteContent(ctx, c.ID); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if docs[c.ID] {
		t.Fatalf("document should be deleted: %v", docs)
	}
	for _, m := range methods {
		if strings.HasPrefix(m, "PUT ") {
			t.Fatalf("Meilisearch API must not use PUT: %s", m)
		}
	}
}
