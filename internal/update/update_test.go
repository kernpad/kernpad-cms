package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVerifySignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manifest{Version: "3.7.0", Sha256: "abc", Size: 42}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.signedPayload()))
	if err := m.VerifySignature(base64.StdEncoding.EncodeToString(pub)); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	m.Version = "3.7.1"
	if err := m.VerifySignature(base64.StdEncoding.EncodeToString(pub)); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	if err := m.VerifySignature("not-a-key"); err == nil {
		t.Fatal("bad key accepted")
	}
}

func TestCheckURLRequiresSignatureWhenKeyConfigured(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{Version: "9.9.9", URL: "http://x/y", Sha256: "aa", Size: 1})
	}))
	defer srv.Close()
	if _, _, err := CheckURL(context.Background(), nil, srv.URL, "1.0.0", base64.StdEncoding.EncodeToString(pub)); err == nil {
		t.Fatal("unsigned manifest accepted with pubkey configured")
	}
}

func TestChannelAndHealthURL(t *testing.T) {
	got := ResolveChannelURL("https://cdn.example.com/{channel}/latest.json", "beta")
	if got != "https://cdn.example.com/beta/latest.json" {
		t.Fatalf("channel url = %q", got)
	}
	if got := ResolveChannelURL("https://cdn.example.com/latest.json", "beta"); got != "https://cdn.example.com/latest.json" {
		t.Fatalf("no placeholder should stay unchanged, got %q", got)
	}
	if NormalizeChannel("BETA") != "beta" || NormalizeChannel("") != "stable" || NormalizeChannel("insider") != "beta" {
		t.Fatal("NormalizeChannel mismatch")
	}
	cases := map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"127.0.0.1:8081": "http://127.0.0.1:8081/healthz",
		"":               "http://127.0.0.1:8080/healthz",
		"[::]:8082":      "http://127.0.0.1:8082/healthz",
	}
	for in, want := range cases {
		if got := HealthURL(in); got != want {
			t.Fatalf("HealthURL(%q)=%q want %q", in, got, want)
		}
	}
}

func TestDownloadResumesPartialFile(t *testing.T) {
	payload := bytes.Repeat([]byte("kernpad-resume-payload-"), 4096)
	sum := sha256.Sum256(payload)
	var rangeSeen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rangeSeen = r.Header.Get("Range")
		http.ServeContent(w, r, "kernpad.exe", time.Now(), bytes.NewReader(payload))
	}))
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "kernpad.exe")
	part := target + ".new.part"
	half := len(payload) / 2
	if err := os.WriteFile(part, payload[:half], 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manifest{Version: "9.9.9", URL: srv.URL, Size: int64(len(payload)), Sha256: hex.EncodeToString(sum[:])}
	staged, err := Download(context.Background(), srv.Client(), m, target)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if rangeSeen == "" {
		t.Fatalf("expected a Range request for the partial file")
	}
	got, err := os.ReadFile(staged)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("resumed file differs: %d vs %d bytes", len(got), len(payload))
	}
}

func TestDownloadRestartsWhenServerIgnoresRange(t *testing.T) {
	payload := []byte("full-body-without-range-support")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "kernpad.exe")
	if err := os.WriteFile(target+".new.part", []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manifest{Version: "9.9.9", URL: srv.URL, Size: int64(len(payload)), Sha256: hex.EncodeToString(sum[:])}
	staged, err := Download(context.Background(), srv.Client(), m, target)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	got, _ := os.ReadFile(staged)
	if !bytes.Equal(got, payload) {
		t.Fatalf("restart produced %q", got)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"v1.0.2", "1.0.1", 1},
		{"1.0.1-beta", "1.0.1", 0},
		{"2.0", "1.9.9", 1},
		// 版本比较夹具，非项目版本：旧纪元 3.x–22.x（含 9.0.0 与 20.x–22.x）
		// 仅用于验证其排在重置后的 1.x+ 之前。
		{"9.0.0", "1.0.0", -1},
		{"1.0.0", "9.0.0", 1},
		{"12.3.4", "2.0.0", -1},
		{"22.6.0", "1.0.0", -1},
		{"1.0.0", "22.6.0", 1},
		{"22.6.0", "22.5.9", 1},
		{"1.10.0", "1.9.0", 1},
		{"2.0.0", "1.99.0", 1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Fatalf("CompareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestCheckAndStage(t *testing.T) {
	payload := []byte("#!/bin/sh\necho kernpad\n")
	sum := sha256.Sum256(payload)
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			_ = json.NewEncoder(w).Encode(Manifest{
				Version: "1.0.1",
				Notes:   "test",
				URL:     srvURL(r) + "/kernpad",
				Sha256:  hex.EncodeToString(sum[:]),
				Size:    int64(len(payload)),
			})
		case "/kernpad":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m, newer, err := CheckURL(context.Background(), nil, srv.URL+"/latest.json", "1.0.0")
	if err != nil || !newer || m.Version != "1.0.1" {
		t.Fatalf("check: %v newer=%v m=%+v", err, newer, m)
	}
	staged, err := Stage(context.Background(), nil, m, dir)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	got, err := os.ReadFile(staged)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("staged content mismatch: %v", err)
	}
}

func TestStageChecksumMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered"))
	}))
	defer srv.Close()
	m := &Manifest{Version: "9.9.9", URL: srv.URL + "/bin", Sha256: "deadbeef", Size: 0}
	if _, err := Stage(context.Background(), nil, m, t.TempDir()); err == nil {
		t.Fatal("expected checksum error")
	}
}

func TestStageRejectsBadURL(t *testing.T) {
	if _, _, err := CheckURL(context.Background(), nil, "ftp://example.com/x.json", "1.0.0"); err == nil {
		t.Fatal("expected scheme error")
	}
}

func srvURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

var _ = filepath.Join
