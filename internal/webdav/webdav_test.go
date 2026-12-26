package webdav

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPutCreatesDirsAndSendsAuth(t *testing.T) {
	var ops []string
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "user" || p != "pass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ops = append(ops, r.Method+" "+r.URL.Path)
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			got, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	c := New(srv.URL+"/dav", "user", "pass")
	payload := []byte("backup-bytes")
	if err := c.Put(context.Background(), "kernpad/kernpad-1.db", payload); err != nil {
		t.Fatalf("put: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("body = %q", got)
	}
	var sawMKCOL bool
	for _, op := range ops {
		if strings.HasPrefix(op, "MKCOL /dav/kernpad") {
			sawMKCOL = true
		}
	}
	if !sawMKCOL {
		t.Fatalf("expected MKCOL for parent collection, ops=%v", ops)
	}
}

func TestPingStatuses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/unauth":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusMultiStatus)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "", "")
	if err := c.Ping(context.Background(), "kernpad"); err != nil {
		t.Fatalf("expected 207 ok, got %v", err)
	}
	if err := c.Ping(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("expected not-found error, got %v", err)
	}
	if err := c.Ping(context.Background(), "unauth"); err == nil || !strings.Contains(err.Error(), "认证失败") {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestQuickURL(t *testing.T) {
	if err := QuickURL("https://dav.example.com/remote.php/dav/files/u"); err != nil {
		t.Fatal(err)
	}
	if err := QuickURL("not-a-url"); err == nil {
		t.Fatal("expected error")
	}
}
