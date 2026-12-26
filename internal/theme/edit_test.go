package theme

import (
	"strings"
	"testing"
	"testing/fstest"
)

func testSet(t *testing.T) (*Set, string) {
	t.Helper()
	emb := fstest.MapFS{
		"t1/theme.yaml":           &fstest.MapFile{Data: []byte("id: t1\nname: Test Theme\nversion: 1.0.0\n")},
		"t1/templates/index.html": &fstest.MapFile{Data: []byte(`<h1>{{ .Site.Title }}</h1>`)},
		"t1/assets/css/style.css": &fstest.MapFile{Data: []byte("h1{color:red}")},
	}
	dir := t.TempDir()
	set, err := Load(emb, dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return set, dir
}

func TestFilesAndEdit(t *testing.T) {
	set, _ := testSet(t)
	files, err := set.Files("t1")
	if err != nil {
		t.Fatalf("files: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("want 3 files, got %v", files)
	}

	if err := set.WriteFile("t1", "templates/index.html", []byte(`<h2>{{ .Site.Title }}</h2>`)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := set.ReadFile("t1", "templates/index.html"); err != nil || !strings.Contains(string(got), "<h2>") {
		t.Fatalf("read after write: %q err=%v", got, err)
	}

	// Validation must reject a broken template and keep the previous content.
	if err := set.WriteFile("t1", "templates/index.html", []byte(`{{ if }}`)); err == nil {
		t.Fatal("expected broken template to be rejected")
	}
	if got, _ := set.ReadFile("t1", "templates/index.html"); !strings.Contains(string(got), "<h2>") {
		t.Fatalf("broken edit was not reverted: %q", got)
	}

	// Path traversal and unsupported extensions are rejected.
	if err := set.WriteFile("t1", "../evil.html", []byte("x")); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
	if err := set.WriteFile("t1", "templates/x.png", []byte("x")); err == nil {
		t.Fatal("expected unsupported extension to be rejected")
	}

	// Restoring one file brings the built-in content back.
	if err := set.RestoreFile("t1", "templates/index.html"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got, _ := set.ReadFile("t1", "templates/index.html"); !strings.Contains(string(got), "<h1>") {
		t.Fatalf("restore did not bring builtin back: %q", got)
	}
}

func TestThemeYAMLValidation(t *testing.T) {
	set, _ := testSet(t)
	if err := set.WriteFile("t1", "theme.yaml", []byte("id: t1\nname: Renamed\nversion: 1.0.1\n")); err != nil {
		t.Fatalf("valid theme.yaml rejected: %v", err)
	}
	if err := set.WriteFile("t1", "theme.yaml", []byte("id: t1\n")); err == nil {
		t.Fatal("theme.yaml without name should be rejected")
	}
}
