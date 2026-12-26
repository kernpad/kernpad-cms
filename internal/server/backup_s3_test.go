package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/storage"
	"kernpad/internal/store"
)

func TestSiteBackupIncludesAndRestoresS3Media(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		key = strings.TrimPrefix(key, "kub/")
		if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
			prefix := r.URL.Query().Get("prefix")
			type item struct {
				Key  string `xml:"Key"`
				Size int    `xml:"Size"`
			}
			type result struct {
				XMLName  xml.Name `xml:"ListBucketResult"`
				IsTrunc  bool     `xml:"IsTruncated"`
				Contents []item   `xml:"Contents"`
			}
			res := result{}
			mu.Lock()
			for k, v := range objects {
				if strings.HasPrefix(k, prefix) {
					res.Contents = append(res.Contents, item{Key: k, Size: len(v)})
				}
			}
			mu.Unlock()
			_ = xml.NewEncoder(w).Encode(res)
			return
		}
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			objects[key] = b
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodGet {
			mu.Lock()
			b, ok := objects[key]
			mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write(b)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer s3.Close()

	root := t.TempDir()
	cfg := &config.Config{
		DataDir: root, MediaDir: filepath.Join(root, "media"), ThemeDir: filepath.Join(root, "themes"),
		PluginDir: filepath.Join(root, "plugins"), BackupDir: filepath.Join(root, "backups"),
		DBPath: filepath.Join(root, "test.db"), Addr: "127.0.0.1:0", Secret: "test",
	}
	for _, d := range []string{cfg.MediaDir, cfg.ThemeDir, cfg.PluginDir, cfg.BackupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	database, err := db.Open(db.SQLite, cfg.DBPath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)
	if err := st.SetDataDir(root); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettings(context.Background(), map[string]string{
		"storage.driver": "s3", "storage.endpoint": s3.URL, "storage.region": "us-east-1",
		"storage.bucket": "kub", "storage.access_key": "ak", "storage.secret_key": "sk",
		"storage.path_prefix": "media", "storage.public_base": s3.URL + "/kub",
		"storage.force_path_style": "1", "storage.private": "1",
		"ops.backup_s3_media": "1", "ops.backup_site": "1",
	}); err != nil {
		t.Fatal(err)
	}
	scfg := storage.FromSettings(st.Settings(context.Background()))
	const key = "media/2026/12/s3-test.txt"
	const body = "hello from s3 media"
	if err := scfg.PutObject(context.Background(), key, "text/plain", []byte(body)); err != nil {
		t.Fatal(err)
	}
	s := &Server{Cfg: cfg, DB: database, Store: st, Version: "test"}
	name, info, _, err := s.buildSiteBackup(context.Background(), cfg.BackupDir, "kernpad-site-")
	if err != nil {
		t.Fatal(err)
	}
	if info == nil || info.Size() == 0 {
		t.Fatal("empty backup")
	}
	path := filepath.Join(cfg.BackupDir, name)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var manifest siteBundleManifest
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		if hdr.Name == "manifest.json" {
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
		}
		if hdr.Name == "s3-media/"+key {
			found = string(data) == body
		}
	}
	if manifest.S3MediaFiles != 1 {
		t.Fatalf("manifest.S3MediaFiles = %d", manifest.S3MediaFiles)
	}
	if !found {
		t.Fatal("s3 media object missing from bundle")
	}

	// Simulate losing the object, then restore from stage into the object store.
	mu.Lock()
	delete(objects, key)
	mu.Unlock()
	stage := t.TempDir()
	if _, err := extractSiteBundle(path, stage); err != nil {
		t.Fatal(err)
	}
	n, err := s.restoreS3MediaFromStage(context.Background(), stage)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("restored %d objects, want 1", n)
	}
	mu.Lock()
	got := string(objects[key])
	mu.Unlock()
	if got != body {
		t.Fatalf("restored object = %q", got)
	}

}
