package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/ids"
	"kernpad/internal/store"
)

// ==================== PITR (point-in-time snapshots) ====================

func (s *Server) pitrDir() string { return filepath.Join(s.backupDir(), "pitr") }

func (s *Server) runPITRSnapshot(ctx context.Context) (string, int64, error) {
	dir := s.pitrDir()
	_ = ensureDir(dir)
	name, info, _, err := s.buildSiteBackup(ctx, dir, "pitr-")
	if err != nil {
		return "", 0, err
	}
	now := time.Now().Format(time.RFC3339)
	_ = s.Store.SetSettings(ctx, map[string]string{
		"ops.pitr_last":      now,
		"ops.pitr_last_file": name,
	})
	s.prunePITR(ctx, dir)
	if s.Logger != nil {
		s.Logger.Info("pitr snapshot created", "file", name, "size", info.Size())
	}
	return name, info.Size(), nil
}

func (s *Server) prunePITR(ctx context.Context, dir string) {
	st := s.Store.Settings(ctx)
	keep, _ := strconv.Atoi(strings.TrimSpace(st["ops.pitr_keep"]))
	if keep <= 0 {
		keep = 96
	}
	if keep > 2000 {
		keep = 2000
	}
	days, _ := strconv.Atoi(strings.TrimSpace(st["ops.pitr_keep_days"]))
	if days <= 0 {
		days = 7
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !isSiteBundleName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{e.Name(), info.ModTime()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	for i, it := range items {
		if i < keep && it.mod.After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, it.name))
	}
}

func (s *Server) runPITRCheck(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["ops.pitr_enabled"] != "1" {
		return
	}
	interval, _ := strconv.Atoi(strings.TrimSpace(st["ops.pitr_interval_minutes"]))
	if interval < 1 {
		interval = 15
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(st["ops.pitr_last"]))
	if err == nil && time.Since(last) < time.Duration(interval)*time.Minute {
		return
	}
	if _, _, err := s.runPITRSnapshot(ctx); err != nil && s.Logger != nil {
		s.Logger.Warn("pitr snapshot failed", "err", err)
	}
}

func (s *Server) listPITR() []map[string]any {
	dir := s.pitrDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0)
	for _, e := range entries {
		if e.IsDir() || !isSiteBundleName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, map[string]any{
			"file": e.Name(), "size": info.Size(), "encrypted": strings.HasSuffix(e.Name(), ".enc"),
			"created_at": info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i]["created_at"].(string) > out[j]["created_at"].(string)
	})
	return out
}

func (s *Server) apiPITRList(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	_, interval, keep, keepFor := s.pitrSecondConfig(r.Context())
	var lastRestore map[string]string
	if raw, err := os.ReadFile(filepath.Join(s.Cfg.DataDir, "pitr.restore.json")); err == nil {
		_ = json.Unmarshal(raw, &lastRestore)
	}
	seconds := s.listPITRSeconds()
	if len(seconds) > 120 {
		seconds = seconds[:120]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": s.listPITR(), "enabled": st["ops.pitr_enabled"] == "1",
		"last": st["ops.pitr_last"], "last_file": st["ops.pitr_last_file"],
		"last_restore":             lastRestore,
		"seconds_enabled":          s.DB.IsSQLite() && st["ops.pitr_second_enabled"] != "0",
		"seconds_interval_seconds": int(interval.Seconds()), "seconds_keep": keep,
		"seconds_keep_minutes": int(keepFor.Minutes()),
		"seconds_last":         st["ops.pitr_second_last"], "seconds": seconds,
	})
}

func (s *Server) apiPITRRun(w http.ResponseWriter, r *http.Request) {
	name, size, err := s.runPITRSnapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, "pitr_failed", err.Error())
		return
	}
	s.audit(r, "backup.pitr", "backup", name, "执行 PITR 时间点快照")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file": name, "size": size})
}

// ==================== incremental whole-site backup ====================

type siteIncFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Size int64  `json:"size"`
	Mode uint32 `json:"mode"`
}

type siteIncManifest struct {
	Version       int           `json:"version"`
	ID            string        `json:"id"`
	CreatedAt     time.Time     `json:"created_at"`
	AppVersion    string        `json:"app_version"`
	Driver        string        `json:"driver"`
	SchemaVersion int           `json:"schema_version"`
	DBFile        string        `json:"db_file"`
	Files         []siteIncFile `json:"files"`
	TotalBytes    int64         `json:"total_bytes"`
	NewObjects    int           `json:"new_objects"`
}

func (s *Server) incSiteDir(ctx context.Context) string {
	if d := strings.TrimSpace(s.Store.Settings(ctx)["ops.incremental_site_dir"]); d != "" {
		return d
	}
	return filepath.Join(s.backupDir(), "site-incremental")
}

func (s *Server) incObjectsDir(dir string) string   { return filepath.Join(dir, "objects") }
func (s *Server) incManifestsDir(dir string) string { return filepath.Join(dir, "manifests") }

func (s *Server) runSiteIncremental(ctx context.Context) (*siteIncManifest, error) {
	dir := s.incSiteDir(ctx)
	objDir := s.incObjectsDir(dir)
	manDir := s.incManifestsDir(dir)
	if err := ensureDir(objDir); err != nil {
		return nil, err
	}
	if err := ensureDir(manDir); err != nil {
		return nil, err
	}
	now := time.Now()
	manifest := &siteIncManifest{
		Version: 1, ID: "inc-" + now.Format("20060102-150405") + fmt.Sprintf("%03d", now.Nanosecond()/1e6) + "-" + ids.New()[:4], CreatedAt: now,
		AppVersion: s.Version, Driver: string(s.DB.D.Driver), Files: []siteIncFile{},
	}
	manifest.SchemaVersion, _ = s.DB.SchemaVersion(ctx)
	addFile := func(arc, abs string) error {
		fi, err := os.Stat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if fi.IsDir() || !fi.Mode().IsRegular() {
			return nil
		}
		hash, size, err := sha256File(abs)
		if err != nil {
			return err
		}
		dst := filepath.Join(objDir, hash)
		if _, statErr := os.Stat(dst); statErr != nil {
			tmp := dst + ".tmp-" + ids.New()
			if err := copyFile(abs, tmp); err != nil {
				_ = os.Remove(tmp)
				return err
			}
			if err := os.Rename(tmp, dst); err != nil {
				_ = os.Remove(tmp)
				return err
			}
			manifest.NewObjects++
		}
		manifest.Files = append(manifest.Files, siteIncFile{Path: arc, Hash: hash, Size: size, Mode: uint32(fi.Mode().Perm())})
		manifest.TotalBytes += size
		return nil
	}
	tmpDir := filepath.Join(dir, ".build-"+now.Format("20060102-150405"))
	if err := ensureDir(tmpDir); err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	if s.DB.IsSQLite() {
		tmpDB := filepath.Join(tmpDir, "kernpad.db")
		if err := s.DB.BackupTo(ctx, tmpDB); err != nil {
			return nil, err
		}
		manifest.DBFile = "database/kernpad.db"
		if err := addFile(manifest.DBFile, tmpDB); err != nil {
			return nil, err
		}
	} else {
		tmpDB := filepath.Join(tmpDir, "kernpad.kpjson")
		f, err := os.Create(tmpDB)
		if err != nil {
			return nil, err
		}
		gz := gzip.NewWriter(f)
		derr := s.DB.DumpTo(ctx, gz)
		cerr := gz.Close()
		if err == nil {
			err = f.Close()
		}
		if derr != nil {
			return nil, derr
		}
		if cerr != nil {
			return nil, cerr
		}
		if err != nil {
			return nil, err
		}
		manifest.DBFile = "database/kernpad.kpjson"
		if err := addFile(manifest.DBFile, tmpDB); err != nil {
			return nil, err
		}
	}
	if keyFile := s.Store.SettingsKeyFile(); keyFile != "" {
		if err := addFile("settings.key", keyFile); err != nil {
			return nil, err
		}
	}
	for _, group := range []struct{ root, prefix string }{
		{s.Cfg.MediaDir, "media"}, {s.Cfg.ThemeDir, "themes"}, {s.Cfg.PluginDir, "plugins"},
	} {
		files, err := collectSiteFiles(group.root, group.prefix)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if err := addFile(f.arc, f.abs); err != nil {
				return nil, err
			}
		}
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Path < manifest.Files[j].Path })
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(manDir, manifest.ID+".json"), raw, 0o600); err != nil {
		return nil, err
	}
	_ = s.Store.SetSettings(ctx, map[string]string{
		"ops.incremental_site_last":    now.Format(time.RFC3339),
		"ops.incremental_site_last_id": manifest.ID,
	})
	s.pruneSiteIncremental(ctx, dir)
	s.emit("backup.incremental_site", map[string]any{"id": manifest.ID, "files": len(manifest.Files), "new_objects": manifest.NewObjects})
	return manifest, nil
}

func (s *Server) pruneSiteIncremental(ctx context.Context, dir string) {
	st := s.Store.Settings(ctx)
	keep, _ := strconv.Atoi(strings.TrimSpace(st["ops.incremental_site_keep"]))
	if keep <= 0 {
		keep = 14
	}
	if keep > 500 {
		keep = 500
	}
	entries, err := os.ReadDir(s.incManifestsDir(dir))
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	removed := map[string]bool{}
	for i, name := range names {
		if i < keep {
			continue
		}
		_ = os.Remove(filepath.Join(s.incManifestsDir(dir), name))
		removed[name] = true
	}
	if len(removed) == 0 {
		return
	}
	// Garbage collect objects not referenced by any remaining manifest.
	used := map[string]bool{}
	for _, name := range names {
		if removed[name] {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.incManifestsDir(dir), name))
		if err != nil {
			continue
		}
		var m siteIncManifest
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		for _, f := range m.Files {
			used[f.Hash] = true
		}
	}
	objs, err := os.ReadDir(s.incObjectsDir(dir))
	if err != nil {
		return
	}
	for _, o := range objs {
		if o.IsDir() || strings.Contains(o.Name(), ".tmp-") {
			continue
		}
		if !used[o.Name()] {
			_ = os.Remove(filepath.Join(s.incObjectsDir(dir), o.Name()))
		}
	}
}

func (s *Server) listSiteIncremental(ctx context.Context) ([]siteIncManifest, error) {
	dir := s.incSiteDir(ctx)
	entries, err := os.ReadDir(s.incManifestsDir(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return []siteIncManifest{}, nil
		}
		return nil, err
	}
	var out []siteIncManifest
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.incManifestsDir(dir), e.Name()))
		if err != nil {
			continue
		}
		var m siteIncManifest
		if json.Unmarshal(raw, &m) != nil || m.ID == "" {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

var incSnapIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func (s *Server) materializeSiteIncremental(ctx context.Context, id string) (string, error) {
	if !incSnapIDRe.MatchString(id) {
		return "", fmt.Errorf("快照 ID 无效")
	}
	dir := s.incSiteDir(ctx)
	raw, err := os.ReadFile(filepath.Join(s.incManifestsDir(dir), id+".json"))
	if err != nil {
		return "", fmt.Errorf("快照不存在")
	}
	var m siteIncManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", fmt.Errorf("快照清单损坏")
	}
	tmpTar := filepath.Join(s.backupDir(), ".inc-restore-"+time.Now().Format("20060102-150405")+".tar.gz")
	f, err := os.Create(tmpTar)
	if err != nil {
		return "", err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	cleanup := func() {
		_ = os.Remove(tmpTar)
	}
	fail := func(err error) (string, error) {
		_ = tw.Close()
		_ = gz.Close()
		_ = f.Close()
		cleanup()
		return "", err
	}
	dbBytes := int64(0)
	dbHash := ""
	counts := map[string]int{}
	writeEntry := func(name string, data []byte, mode int64) error {
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: m.CreatedAt}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	for _, fi := range m.Files {
		objPath := filepath.Join(s.incObjectsDir(dir), fi.Hash)
		data, err := os.ReadFile(objPath)
		if err != nil {
			return fail(fmt.Errorf("快照缺少对象 %s", fi.Hash))
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != fi.Hash {
			return fail(fmt.Errorf("对象 %s 校验失败", fi.Hash))
		}
		if err := writeEntry(fi.Path, data, int64(fi.Mode)); err != nil {
			return fail(err)
		}
		switch {
		case fi.Path == m.DBFile:
			dbBytes = fi.Size
			dbHash = fi.Hash
		case strings.HasPrefix(fi.Path, "media/"):
			counts["media"]++
		case strings.HasPrefix(fi.Path, "themes/"):
			counts["themes"]++
		case strings.HasPrefix(fi.Path, "plugins/"):
			counts["plugins"]++
		}
	}
	manifest := siteBundleManifest{
		Version: siteBundleVersion, AppVersion: m.AppVersion, CreatedAt: m.CreatedAt,
		Driver: m.Driver, SchemaVersion: m.SchemaVersion, DBFile: m.DBFile,
		DBBytes: dbBytes, DBSha256: dbHash, MediaFiles: counts["media"],
		ThemeFiles: counts["themes"], PluginFiles: counts["plugins"],
		HasSettings: true,
	}
	for _, fi := range m.Files {
		if fi.Path == "settings.key" {
			manifest.HasSettings = true
		}
	}
	mj, _ := json.MarshalIndent(manifest, "", "  ")
	if err := writeEntry("manifest.json", mj, 0o644); err != nil {
		return fail(err)
	}
	if err := tw.Close(); err != nil {
		return fail(err)
	}
	if err := gz.Close(); err != nil {
		cleanup()
		return "", err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", err
	}
	return tmpTar, nil
}

func (s *Server) runSiteIncrementalCheck(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["ops.incremental_site_enabled"] != "1" {
		return
	}
	hours, _ := strconv.Atoi(strings.TrimSpace(st["ops.incremental_site_interval_hours"]))
	if hours <= 0 {
		hours = 24
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(st["ops.incremental_site_last"]))
	if err == nil && time.Since(last) < time.Duration(hours)*time.Hour {
		return
	}
	if _, err := s.runSiteIncremental(ctx); err != nil && s.Logger != nil {
		s.Logger.Warn("site incremental backup failed", "err", err)
	}
}

func (s *Server) apiSiteIncList(w http.ResponseWriter, r *http.Request) {
	items, err := s.listSiteIncremental(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "enabled": st["ops.incremental_site_enabled"] == "1",
		"last": st["ops.incremental_site_last"], "last_id": st["ops.incremental_site_last_id"],
	})
}

func (s *Server) apiSiteIncRun(w http.ResponseWriter, r *http.Request) {
	m, err := s.runSiteIncremental(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, "inc_failed", err.Error())
		return
	}
	s.audit(r, "backup.incremental_site", "backup", m.ID, "执行整站增量备份")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "snapshot": m})
}

func (s *Server) apiSiteIncRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Snapshot    string `json:"snapshot"`
		Passphrase  string `json:"passphrase"`
		SkipProtect bool   `json:"skip_protect"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	tarPath, err := s.materializeSiteIncremental(r.Context(), strings.TrimSpace(req.Snapshot))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_snapshot", err.Error())
		return
	}
	defer os.Remove(tarPath)
	s.restoreMu.Lock()
	res, status, code, msg := s.restoreAnyBackup(r.Context(), tarPath, "inc-site-"+req.Snapshot+".tar.gz", !req.SkipProtect)
	s.restoreMu.Unlock()
	if code != "" {
		writeError(w, status, code, msg)
		return
	}
	s.audit(r, "backup.restore_incremental", "backup", req.Snapshot, "从整站增量快照恢复（保护备份："+res.Protect+"）")
	writeJSON(w, status, res)
	if res.Restart {
		go func() {
			time.Sleep(700 * time.Millisecond)
			if res.restartMode == "systemd" {
				os.Exit(1)
			}
			os.Exit(0)
		}()
	}
}

// ==================== drill run history & report ====================

func (s *Server) recordDrill(ctx context.Context, trigger, status, backup, summary, errMsg string, durMs int64) {
	run := &store.DrillRun{
		ID: ids.New(), TriggerSource: trigger, Status: status, Backup: backup,
		Summary: summary, Error: errMsg, DurationMs: durMs, CreatedAt: time.Now().Format(time.RFC3339),
	}
	_ = s.Store.AddDrillRun(ctx, run)
}

func (s *Server) apiDrillRuns(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListDrillRuns(r.Context(), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "last": st["ops.drill_last"],
		"last_status": st["ops.drill_last_status"], "result": st["ops.drill_result"],
		"interval_hours": st["ops.drill_interval_hours"], "alert_fail": st["ops.drill_alert_fail"] != "0",
	})
}

func (s *Server) apiDrillRunNow(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	err := s.runScheduledDrill(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": err == nil, "duration_ms": time.Since(start).Milliseconds(),
		"error": errString(err),
	})
}

// ==================== small helpers ====================

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
