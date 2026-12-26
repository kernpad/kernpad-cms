package logring

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// RotatingFile is a minimal size based log writer: when the active file grows
// past MaxBytes it is renamed to path.1, older files shift to .2 and so on,
// and at most Keep archived files are retained. It is safe for concurrent use.
type RotatingFile struct {
	Path     string
	MaxBytes int64
	Keep     int

	mu   sync.Mutex
	file *os.File
	size int64
}

// NewRotatingFile opens (or creates) the log file for appending.
func NewRotatingFile(path string, maxMB, keep int) (*RotatingFile, error) {
	if maxMB <= 0 {
		maxMB = 10
	}
	if keep <= 0 {
		keep = 5
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &RotatingFile{Path: path, MaxBytes: int64(maxMB) << 20, Keep: keep, file: f, size: st.Size()}, nil
}

func (w *RotatingFile) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return 0, fmt.Errorf("log file closed")
	}
	if w.size+int64(len(p)) > w.MaxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingFile) rotateLocked() error {
	if err := w.file.Close(); err != nil {
		return err
	}
	// Drop the oldest archive, then shift every archive up by one.
	_ = os.Remove(fmt.Sprintf("%s.%d", w.Path, w.Keep))
	for i := w.Keep - 1; i >= 1; i-- {
		old := fmt.Sprintf("%s.%d", w.Path, i)
		if _, err := os.Stat(old); err == nil {
			_ = os.Rename(old, fmt.Sprintf("%s.%d", w.Path, i+1))
		}
	}
	if err := os.Rename(w.Path, w.Path+".1"); err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(w.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	w.file = f
	w.size = 0
	return nil
}

func (w *RotatingFile) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
