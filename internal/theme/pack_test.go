package theme

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const demoIndex = `{{ define "index-content" }}<h1>{{ .Site.Title }}</h1>{{ end }}`

func demoFiles(id string) map[string]string {
	return map[string]string{
		"theme.yaml":            "id: " + id + "\nname: Demo Theme\nversion: 1.0.0\nauthor: tester\n",
		"templates/index.html":  demoIndex,
		"templates/post.html":   `{{ define "post-content" }}<article>{{ .Post.Title }}</article>{{ end }}`,
		"templates/layout.html": `<!doctype html><html><body>{{ template "index-content" . }}</body></html>`,
		"assets/css/style.css":  "body{color:#111}",
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	dir := t.TempDir()
	set, err := Load(nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := set.ImportZip(buildZip(t, demoFiles("demo"))); err != nil {
		t.Fatalf("import: %v", err)
	}
	if set.Get("demo") == nil {
		t.Fatal("theme not registered after import")
	}
	data, filename, err := set.Export("demo")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.HasPrefix(filename, "demo-1.0.0") {
		t.Fatalf("filename = %q", filename)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range zr.File {
		if f.Name == "theme.yaml" || f.Name == "templates/index.html" {
			found = true
		}
	}
	if !found {
		t.Fatal("exported zip is missing theme.yaml or templates")
	}
}

func TestImportDuplicateAndUnsafe(t *testing.T) {
	dir := t.TempDir()
	set, _ := Load(nil, dir)
	if _, err := set.ImportZip(buildZip(t, demoFiles("demo"))); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if _, err := set.ImportZip(buildZip(t, demoFiles("demo"))); !errors.Is(err, ErrThemeExists) {
		t.Fatalf("duplicate import err = %v", err)
	}
	slip := demoFiles("slip")
	slip["../evil.html"] = "x"
	if _, err := set.ImportZip(buildZip(t, slip)); !errors.Is(err, ErrThemePackInvalid) {
		t.Fatalf("zip-slip err = %v", err)
	}
	bad := demoFiles("bad")
	bad["templates/index.html"] = "{{ if }}"
	if _, err := set.ImportZip(buildZip(t, bad)); !errors.Is(err, ErrThemePackInvalid) {
		t.Fatalf("bad template err = %v", err)
	}
}

func TestImportSingleFolderPackage(t *testing.T) {
	dir := t.TempDir()
	set, _ := Load(nil, dir)
	files := map[string]string{}
	for k, v := range demoFiles("foldered") {
		files["foldered/"+k] = v
	}
	if _, err := set.ImportZip(buildZip(t, files)); err != nil {
		t.Fatalf("foldered import: %v", err)
	}
	if set.Get("foldered") == nil {
		t.Fatal("foldered theme not registered")
	}
}

func TestImportDotSlashPrefix(t *testing.T) {
	dir := t.TempDir()
	set, _ := Load(nil, dir)
	files := map[string]string{}
	for k, v := range demoFiles("dotslash") {
		files["./"+k] = v
	}
	if _, err := set.ImportZip(buildZip(t, files)); err != nil {
		t.Fatalf("dot-slash import: %v", err)
	}
	if set.Get("dotslash") == nil {
		t.Fatal("dot-slash theme not registered")
	}
}
