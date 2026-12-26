// Command mocks3 is a tiny S3-compatible endpoint for local development and
// tests: it accepts any PUT, serves bytes back with CORS headers and answers
// ListObjectsV2 (list-type=2) with the files on disk. It does NOT verify
// signatures; use it only to exercise presign → PUT → commit flows locally.
package main

import (
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type object struct {
	Key          string    `xml:"Key"`
	LastModified time.Time `xml:"LastModified"`
	Size         int64     `xml:"Size"`
}

func main() {
	addr := flag.String("addr", "127.0.0.1:9099", "listen address")
	dir := flag.String("dir", "data-mocks3", "storage directory")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		log.Fatal(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,PUT,DELETE,HEAD,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		key = strings.TrimPrefix(key, "kub/") // path-style bucket
		if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
			list(w, *dir, r.URL.Query().Get("prefix"))
			return
		}
		if key == "" || strings.Contains(key, "..") {
			http.Error(w, "bad key", http.StatusBadRequest)
			return
		}
		full := filepath.Join(*dir, filepath.FromSlash(key))
		switch r.Method {
		case http.MethodPut:
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			f, err := os.Create(full)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			n, err := io.Copy(f, r.Body)
			f.Close()
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("ETag", fmt.Sprintf("\"%d\"", n))
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet, http.MethodHead:
			f, err := os.Open(full)
			if err != nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			defer f.Close()
			st, _ := f.Stat()
			http.ServeContent(w, r, st.Name(), st.ModTime(), f)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	log.Printf("mock s3 on http://%s (dir %s)", *addr, *dir)
	log.Fatal(http.ListenAndServe(*addr, handler))
}

func list(w http.ResponseWriter, dir, prefix string) {
	var objs []object
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		objs = append(objs, object{Key: key, LastModified: info.ModTime().UTC(), Size: info.Size()})
		return nil
	})
	sort.Slice(objs, func(i, j int) bool { return objs[i].Key < objs[j].Key })
	type result struct {
		XMLName  xml.Name `xml:"ListBucketResult"`
		Contents []object `xml:"Contents"`
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(result{Contents: objs})
}
