package server

import (
	"context"
	"testing"
)

// TestStartAutoUpdateBusy verifies the concurrent-run guard.
func TestStartAutoUpdateBusy(t *testing.T) {
	s := &Server{}
	s.autoRunMu.Lock()
	defer s.autoRunMu.Unlock()
	ok, msg := s.startAutoUpdate(context.Background())
	if ok {
		t.Fatal("startAutoUpdate should refuse when already running")
	}
	if msg != "自动更新正在执行" {
		t.Fatalf("unexpected message: %q", msg)
	}
}

// TestRunPluginAutoUpdateLockedBusy verifies the sync path guard.
func TestRunPluginAutoUpdateLockedBusy(t *testing.T) {
	s := &Server{}
	s.autoRunMu.Lock()
	defer s.autoRunMu.Unlock()
	if _, err := s.runPluginAutoUpdateLocked(context.Background()); err == nil {
		t.Fatal("expected busy error")
	}
}
