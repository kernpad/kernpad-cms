package store

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSettingsKeyRawWhitespaceBytes(t *testing.T) {
	dir := t.TempDir()
	raw := bytes.Repeat([]byte{'a'}, 32)
	raw[0] = ' '
	raw[len(raw)-1] = '\n'
	if err := os.WriteFile(filepath.Join(dir, "settings.key"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettingsKey(dir)
	if err != nil {
		t.Fatalf("load raw key: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("raw key changed: got %q want %q", got, raw)
	}
}

func TestSettingsKeyFirstStartRace(t *testing.T) {
	dir := t.TempDir()
	const workers = 16
	keys := make([][]byte, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			keys[idx], errs[idx] = loadSettingsKey(dir)
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if !bytes.Equal(keys[i], keys[0]) {
			t.Fatalf("worker %d got a different key", i)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "settings.key"))
	if err != nil || info.Size() != 32 {
		t.Fatalf("settings.key size = %v, err = %v", info, err)
	}
}
