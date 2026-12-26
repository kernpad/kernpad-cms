package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func newFeatureFixture(t *testing.T) (*Server, *model.User) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = dir
	cfg.DBPath = filepath.Join(dir, "kernpad.db")
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.ThemeDir = filepath.Join(dir, "themes")
	cfg.PluginDir = filepath.Join(dir, "plugins")
	cfg.BackupDir = filepath.Join(dir, "backups")
	for _, d := range []string{cfg.MediaDir, cfg.ThemeDir, cfg.PluginDir, cfg.BackupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	database, err := db.Open(db.SQLite, cfg.DBPath, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	st := store.New(database)
	_ = st.SetDataDir(dir)
	s := &Server{Store: st, DB: database, Cfg: &cfg, Logger: slog.Default(), pageCache: newPageCache()}
	u := &model.User{Username: "root", Email: "root@test.local", Role: model.RoleSuperAdmin, Status: "active"}
	if err := st.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return s, u
}

func TestSiteBundleRestoreIsHotAndTransactional(t *testing.T) {
	s, admin := newFeatureFixture(t)
	ctx := context.Background()
	if err := s.Store.SetSettings(ctx, map[string]string{"site.title": "恢复前标题"}); err != nil {
		t.Fatal(err)
	}
	old := &model.Content{Type: "post", Title: "恢复前文章", ContentRaw: "old", Status: model.ContentPublished, AuthorID: admin.ID}
	if err := s.Store.CreateContent(ctx, old); err != nil {
		t.Fatal(err)
	}
	name, _, _, err := s.buildSiteBackup(ctx, s.Cfg.BackupDir, "kernpad-site-")
	if err != nil {
		t.Fatal(err)
	}
	// Mutate state after the snapshot; the restore must bring the old state
	// back inside the running process without writing restore.pending.
	if err := s.Store.SetSettings(ctx, map[string]string{"site.title": "恢复后标题"}); err != nil {
		t.Fatal(err)
	}
	added := &model.Content{Type: "post", Title: "快照后新增", ContentRaw: "new", Status: model.ContentPublished, AuthorID: admin.ID}
	if err := s.Store.CreateContent(ctx, added); err != nil {
		t.Fatal(err)
	}
	res, status, ecode, emsg := s.restoreSiteBundleInternal(ctx, filepath.Join(s.Cfg.BackupDir, name), name, "teststamp", restoreResult{})
	if status != 200 || ecode != "" {
		t.Fatalf("restore failed: status=%d code=%s msg=%s", status, ecode, emsg)
	}
	if !res.OK || !res.Hot || res.Restart {
		t.Fatalf("expected hot in-process restore, got %+v", res)
	}
	if got := s.Store.Settings(ctx)["site.title"]; got != "恢复前标题" {
		t.Fatalf("settings not hot-reloaded: %q", got)
	}
	if _, err := s.Store.ContentByID(ctx, added.ID); err == nil {
		t.Fatal("content added after snapshot should be rolled back")
	}
	if _, err := os.Stat(filepath.Join(s.Cfg.DataDir, "restore.pending")); err == nil {
		t.Fatal("hot restore must not leave a restart marker")
	}
}

func TestSecondPITRSnapshotAndHotRestore(t *testing.T) {
	s, _ := newFeatureFixture(t)
	ctx := context.Background()
	if err := s.Store.SetSettings(ctx, map[string]string{
		"site.title": "秒级快照前", "ops.pitr_second_enabled": "1", "ops.pitr_second_keep": "10",
	}); err != nil {
		t.Fatal(err)
	}
	name, size, err := s.runPITRSecondSnapshot(ctx)
	if err != nil || size == 0 || !strings.HasSuffix(name, ".db") {
		t.Fatalf("snapshot: name=%q size=%d err=%v", name, size, err)
	}
	if list := s.listPITRSeconds(); len(list) == 0 || list[0].File != name {
		t.Fatalf("snapshot not listed: %+v", list)
	}
	if err := s.Store.SetSettings(ctx, map[string]string{"site.title": "秒级快照后"}); err != nil {
		t.Fatal(err)
	}
	res, status, ecode, emsg := s.restoreAnyBackup(ctx, filepath.Join(s.pitrSecondDir(), name), name, false)
	if status != 200 || ecode != "" {
		t.Fatalf("restore second snapshot failed: status=%d code=%s msg=%s", status, ecode, emsg)
	}
	if !res.OK || !res.Hot {
		t.Fatalf("expected hot restore from second snapshot, got %+v", res)
	}
	if got := s.Store.Settings(ctx)["site.title"]; got != "秒级快照前" {
		t.Fatalf("second snapshot not restored: %q", got)
	}
}

func TestIntegrationEnvOverridesSettings(t *testing.T) {
	s, _ := newFeatureFixture(t)
	t.Setenv("KERNPAD_REDIS_ADDR", "redis:6379")
	t.Setenv("KERNPAD_REDIS_PASSWORD", "pw")
	t.Setenv("KERNPAD_MEILI_HOST", "http://meili:7700")
	t.Setenv("KERNPAD_MEILI_KEY", "mk")
	t.Setenv("KERNPAD_STORAGE_DRIVER", "s3")
	t.Setenv("KERNPAD_STORAGE_ENDPOINT", "https://objects.example.test")
	t.Setenv("KERNPAD_STORAGE_BUCKET", "kernpad-media")
	t.Setenv("KERNPAD_STORAGE_ACCESS_KEY", "ak")
	t.Setenv("KERNPAD_STORAGE_SECRET_KEY", "sk")
	t.Setenv("KERNPAD_STORAGE_PATH_PREFIX", "media")
	t.Setenv("KERNPAD_STORAGE_PRIVATE", "true")
	t.Setenv("KERNPAD_STORAGE_FORCE_PATH_STYLE", "false")
	s.applyIntegrationEnv(context.Background())
	st := s.Store.Settings(context.Background())
	if st["cache.shared"] != "1" || st["cache.backend"] != "redis" || st["cache.redis_addr"] != "redis:6379" {
		t.Fatalf("redis env not applied: %+v", st)
	}
	if st["search.meili_host"] != "http://meili:7700" || st["search.meili_key"] != "mk" {
		t.Fatalf("meili env not applied: %+v", st)
	}
	if st["storage.driver"] != "s3" || st["storage.bucket"] != "kernpad-media" ||
		st["storage.private"] != "1" || st["storage.force_path_style"] != "0" ||
		s.Store.MediaBaseURL != "/media/proxy" {
		t.Fatalf("storage env not applied: %+v base=%q", st, s.Store.MediaBaseURL)
	}
}
