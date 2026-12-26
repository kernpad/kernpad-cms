package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverInterruptedUpdate(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "kernpad")
	backup := target + ".bak"
	if err := os.WriteFile(target, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target+".new", []byte("staged"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WritePending(dir, PendingUpdate{Target: target, Backup: backup, FromVersion: "1.0.0", ToVersion: "1.0.1"}); err != nil {
		t.Fatal(err)
	}
	rec, recovered, err := RecoverInterruptedUpdate(dir, target, "1.0.1")
	if err != nil || !recovered || rec == nil {
		t.Fatalf("recovery failed: recovered=%v rec=%v err=%v", recovered, rec, err)
	}
	if rec.Status != "recovered_on_boot" || rec.CurrentVersion != "1.0.1" || len(rec.CleanedFiles) != 1 {
		t.Fatalf("unexpected recovery record: %+v", rec)
	}
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Fatal("staged .new file should have been cleaned")
	}
	if _, err := os.Stat(PendingUpdatePath(dir)); !os.IsNotExist(err) {
		t.Fatal("pending marker should have been removed")
	}
	if got, err := ReadRecoveryState(dir); err != nil || got.Status != "recovered_on_boot" {
		t.Fatalf("state not persisted: %+v %v", got, err)
	}
	_, recovered, err = RecoverInterruptedUpdate(dir, target, "1.0.1")
	if err != nil || recovered {
		t.Fatal("second recovery should be a no-op")
	}
}

func TestRecoverRestoresMissingTargetFromBackup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "kernpad")
	backup := target + ".bak"
	if err := os.WriteFile(backup, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WritePending(dir, PendingUpdate{Target: target, Backup: backup}); err != nil {
		t.Fatal(err)
	}
	rec, recovered, err := RecoverInterruptedUpdate(dir, target, "1.0.0")
	if err != nil || !recovered || rec == nil || !rec.RestoredBackup {
		t.Fatalf("expected missing target restore: %+v %v %v", rec, recovered, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "old" {
		t.Fatalf("backup not restored: %q %v", data, err)
	}
}
