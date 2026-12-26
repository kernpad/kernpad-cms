package leader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConsulElectionLifecycle(t *testing.T) {
	var released atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/session/create" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ID":"sess-1"}`))
		case strings.HasPrefix(r.URL.Path, "/v1/kv/") && r.Method == http.MethodPut:
			if r.URL.Query().Get("acquire") != "sess-1" {
				http.Error(w, "bad acquire", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte("true"))
		case strings.HasPrefix(r.URL.Path, "/v1/session/renew/"):
			_, _ = w.Write([]byte(`[{"Session":"sess-1"}]`))
		case strings.HasPrefix(r.URL.Path, "/v1/session/destroy/"):
			released.Store(true)
			_, _ = w.Write([]byte("true"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	e := New(Config{Backend: "consul", URL: srv.URL, Key: "kernpad/leader", TTL: 10 * time.Second})
	ok, err := e.Acquire(context.Background())
	if err != nil || !ok {
		t.Fatalf("acquire failed: ok=%v err=%v", ok, err)
	}
	if !e.Held() || e.InstanceID() == "" {
		t.Fatal("election not held or instance id empty")
	}
	if err := e.Renew(context.Background()); err != nil {
		t.Fatalf("renew failed: %v", err)
	}
	if err := e.Release(context.Background()); err != nil {
		t.Fatalf("release failed: %v", err)
	}
	if !released.Load() || e.Held() {
		t.Fatal("release did not call consul or clear held state")
	}
}

func TestEtcdUnsupportedBackend(t *testing.T) {
	e := New(Config{Backend: "bogus", URL: "http://127.0.0.1:1"})
	if e.Ready() {
		t.Fatal("bogus backend marked ready")
	}
	if _, err := e.Acquire(context.Background()); err == nil {
		t.Fatal("expected error for bogus backend")
	}
}
