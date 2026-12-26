package logring

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRotatingFileRotatesAndKeepsAtMostN guards the operator promise that
// log.rotate=1 never lets the active log grow without bound and never keeps
// more than log.keep archives.
func TestRotatingFileRotatesAndKeepsAtMostN(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	w, err := NewRotatingFile(path, 1, 2) // 1 MiB, keep 2 archives
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	chunk := make([]byte, 64*1024)
	for i := range chunk {
		chunk[i] = 'x'
	}
	for i := 0; i < 40; i++ { // ~2.5 MiB → at least two rotations
		if _, err := w.Write(chunk); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, name := range []string{"app.log", "app.log.1", "app.log.2"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("expected %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "app.log.3")); err == nil {
		t.Fatal("app.log.3 should not exist with keep=2")
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > 1<<20 {
		t.Fatalf("active log grew past MaxBytes: %d", st.Size())
	}
}
