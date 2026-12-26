// Command mockdav is a tiny WebDAV-ish server for local verification of the
// backup uploader. It supports MKCOL, PUT and PROPFIND (depth 0) and stores
// files under -root.
package main

import (
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9098", "listen address")
	root := flag.String("root", "data-mockdav", "storage root")
	flag.Parse()
	_ = os.MkdirAll(*root, 0o755)

	h := func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
		target := filepath.Join(*root, filepath.FromSlash(rel))
		switch r.Method {
		case "MKCOL":
			if err := os.MkdirAll(target, 0o755); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			f, err := os.Create(target)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			_, err = io.Copy(f, r.Body)
			f.Close()
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			if _, err := os.Stat(target); err != nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
		default:
			w.Header().Set("Allow", "MKCOL, PUT, PROPFIND")
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}
	log.Printf("mockdav listening on %s root=%s", *addr, *root)
	log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(h)))
}
