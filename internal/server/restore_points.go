package server

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/db"
)

func (s *Server) restorePointsDir() string {
	dir := filepath.Join(s.backupDir(), "restore-points")
	_ = ensureDir(dir)
	return dir
}

// createRestorePoint builds an automatic/manual full-site bundle in the
// dedicated restore-points directory (never uploaded/mirrored automatically).
func (s *Server) createRestorePoint(ctx context.Context) (string, int64, error) {
	dir := s.restorePointsDir()
	name, info, _, err := s.buildSiteBackup(ctx, dir, "restore-point-")
	if err != nil {
		return "", 0, err
	}
	s.pruneRestorePoints(ctx)
	return name, info.Size(), nil
}

func (s *Server) pruneRestorePoints(ctx context.Context) {
	dir := s.restorePointsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	st := s.Store.Settings(ctx)
	keep, _ := strconv.Atoi(st["ops.restore_points_keep"])
	if keep <= 0 {
		keep = 24
	}
	days, _ := strconv.Atoi(st["ops.restore_points_keep_days"])
	var cutoff time.Time
	if days > 0 {
		cutoff = time.Now().AddDate(0, 0, -days)
	}
	type item struct {
		name string
		at   time.Time
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !isBackupFileName(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			items = append(items, item{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].at.After(items[j].at) })
	for i, it := range items {
		if i < keep && (cutoff.IsZero() || !it.at.Before(cutoff)) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, it.name))
		_ = os.Remove(filepath.Join(dir, it.name+".settings.key"))
	}
}

type restorePointItem struct {
	File      string    `json:"file"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	Encrypted bool      `json:"encrypted"`
	Site      bool      `json:"site"`
}

func (s *Server) listRestorePoints() []restorePointItem {
	dir := s.restorePointsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []restorePointItem{}
	}
	items := make([]restorePointItem, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !isBackupFileName(name) || strings.HasPrefix(name, ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, restorePointItem{File: name, Size: info.Size(), CreatedAt: info.ModTime(),
			Encrypted: strings.HasSuffix(name, ".enc"), Site: isSiteBundleName(name)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	return items
}

func (s *Server) apiRestorePointList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.listRestorePoints()})
}

func (s *Server) apiRestorePointCreate(w http.ResponseWriter, r *http.Request) {
	name, size, err := s.createRestorePoint(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "restore_point_failed", "创建恢复点失败："+err.Error())
		return
	}
	s.audit(r, "backup.restore_point", "backup", name, "创建自动/手动恢复点")
	writeJSON(w, http.StatusOK, map[string]any{"file": name, "size": size, "created_at": time.Now()})
}

func (s *Server) apiRestorePointDelete(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(chi.URLParam(r, "name"))
	if name == "" || name == "." || name == ".." || !isBackupFileName(name) {
		writeError(w, http.StatusBadRequest, "bad_file", "恢复点文件名不正确")
		return
	}
	dir := s.restorePointsDir()
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "找不到该恢复点")
		return
	}
	_ = os.Remove(filepath.Join(dir, name+".settings.key"))
	s.audit(r, "backup.restore_point_delete", "backup", name, "删除恢复点")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiRestorePointCleanup(w http.ResponseWriter, r *http.Request) {
	s.pruneRestorePoints(r.Context())
	n := s.cleanupRestoreArtifacts(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": n})
}

// runRestorePointsWorker creates periodic full-site restore points when enabled.
func (s *Server) runRestorePointsWorker(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["ops.restore_points_enabled"] == "0" {
		s.cleanupRestoreArtifacts(ctx)
		return
	}
	interval, _ := strconv.Atoi(st["ops.restore_points_interval_minutes"])
	if interval <= 0 {
		interval = 60
	}
	if interval < 5 {
		interval = 5
	}
	latest := time.Time{}
	for _, it := range s.listRestorePoints() {
		if it.CreatedAt.After(latest) {
			latest = it.CreatedAt
		}
	}
	if latest.IsZero() || time.Since(latest) >= time.Duration(interval)*time.Minute {
		if name, size, err := s.createRestorePoint(ctx); err != nil {
			if s.Logger != nil {
				s.Logger.Warn("restore point failed", "err", err)
			}
		} else if s.Logger != nil {
			s.Logger.Info("restore point created", "file", name, "size", size)
		}
	}
	s.cleanupRestoreArtifacts(ctx)
}

type restoreRecord struct {
	Source    string    `json:"source"`
	Protect   string    `json:"protect,omitempty"`
	Status    string    `json:"status"`
	Message   string    `json:"message,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Server) restoreRecordPath() string {
	return filepath.Join(s.Cfg.DataDir, "restore.last.json")
}

func (s *Server) saveRestoreRecord(rec restoreRecord) {
	rec.UpdatedAt = time.Now().UTC()
	if data, err := json.MarshalIndent(rec, "", "  "); err == nil {
		_ = writeFileAtomic(s.restoreRecordPath(), data, 0o600)
	}
}

func (s *Server) loadRestoreRecord() restoreRecord {
	var rec restoreRecord
	if data, err := os.ReadFile(s.restoreRecordPath()); err == nil {
		_ = json.Unmarshal(data, &rec)
	}
	return rec
}

func (s *Server) apiRestoreStatus(w http.ResponseWriter, r *http.Request) {
	pending := false
	if _, err := os.Stat(filepath.Join(s.Cfg.DataDir, "restore.pending")); err == nil {
		pending = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"last": s.loadRestoreRecord(), "pending": pending,
		"protect_dir": s.backupDir(), "restore_points": s.listRestorePoints(),
	})
}

// apiRestoreRollback restores the automatic pre-restore protection snapshot
// captured by the last restore (without creating another protection backup).
func (s *Server) apiRestoreRollback(w http.ResponseWriter, r *http.Request) {
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	rec := s.loadRestoreRecord()
	if rec.Protect == "" {
		writeError(w, http.StatusBadRequest, "no_rollback", "没有可回滚的恢复前保护备份")
		return
	}
	src := filepath.Join(s.backupDir(), filepath.Base(rec.Protect))
	if _, err := os.Stat(src); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "恢复前保护备份不存在")
		return
	}
	plainPath, cleanup, err := s.decryptRestoreSource(src, filepath.Base(rec.Protect), "")
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_backup", err.Error())
		return
	}
	defer cleanup()
	res, status, code, msg := s.restoreAnyBackup(r.Context(), plainPath, filepath.Base(rec.Protect), false)
	if code != "" {
		writeError(w, status, code, msg)
		return
	}
	s.saveRestoreRecord(restoreRecord{Source: filepath.Base(rec.Protect), Protect: rec.Protect,
		Status: map[bool]string{true: "pending_restart", false: "applied"}[res.Pending != ""], Message: msg})
	s.audit(r, "backup.rollback", "backup", filepath.Base(rec.Protect), "回滚到恢复前保护备份")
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

type restoreResult struct {
	OK           bool     `json:"ok"`
	Applied      bool     `json:"applied"`
	Pending      string   `json:"pending,omitempty"`
	Restart      bool     `json:"restart"`
	Hot          bool     `json:"hot,omitempty"`
	Tables       int      `json:"tables,omitempty"`
	Rows         int      `json:"rows,omitempty"`
	Directories  []string `json:"directories,omitempty"`
	S3MediaFiles int      `json:"s3_media_files,omitempty"`
	Manifest     any      `json:"manifest,omitempty"`
	Protect      string   `json:"protect,omitempty"`
	Message      string   `json:"message"`
	restartMode  string
}

// decryptRestoreSource decrypts an encrypted backup to a temporary plain file.
func (s *Server) decryptRestoreSource(src, name, pass string) (string, func(), error) {
	if !strings.HasSuffix(name, ".enc") && !isEncryptedFile(src) {
		return src, func() {}, nil
	}
	if pass == "" {
		pass = s.Store.Settings(context.Background())["ops.backup_passphrase"]
	}
	if pass == "" {
		return "", func() {}, errors.New("该备份已加密，请输入备份密码")
	}
	base := strings.TrimSuffix(name, ".enc")
	tmp := filepath.Join(s.backupDir(), "restore-"+time.Now().Format("20060102-150405")+"-"+base)
	if err := decryptFile(src, tmp, pass); err != nil {
		_ = os.Remove(tmp)
		return "", func() {}, err
	}
	cleanup := func() { _ = os.Remove(tmp) }
	return tmp, cleanup, nil
}

// restoreAnyBackup restores a plain (already decrypted) backup file:
// full-site .tar.gz, logical .kpjson (gzip JSON) or SQLite .db (including
// cross-database restores of matching schema versions).
func (s *Server) restoreAnyBackup(ctx context.Context, plainPath, displayName string, protect bool) (restoreResult, int, string, string) {
	stamp := time.Now().Format("20060102-150405")
	res := restoreResult{}
	if !isBackupFileName(displayName) {
		return res, http.StatusBadRequest, "bad_file", "备份文件名不正确"
	}
	if protect {
		pname, _, _, err := s.buildSiteBackup(ctx, s.backupDir(), "pre-restore-")
		if err != nil {
			return res, http.StatusInternalServerError, "restore_failed", "恢复前保护备份失败：" + err.Error()
		}
		res.Protect = pname
		s.saveRestoreRecord(restoreRecord{Source: displayName, Protect: pname, Status: "protect_created"})
	}
	switch {
	case isSiteBundleName(displayName):
		return s.restoreSiteBundleInternal(ctx, plainPath, displayName, stamp, res)
	case strings.HasSuffix(plainPath, ".kpjson"):
		return s.restoreLogicalBackup(ctx, plainPath, displayName, true, res)
	case strings.HasSuffix(plainPath, ".db"):
		if s.DB.IsSQLite() {
			return s.restoreSQLiteFile(ctx, plainPath, displayName, res)
		}
		return s.restoreSQLiteToOther(ctx, plainPath, displayName, res)
	}
	return res, http.StatusBadRequest, "bad_backup", "不支持的备份格式"
}

func (s *Server) finishRestoreResult(res restoreResult, displayName string) (restoreResult, int, string, string) {
	res.OK = true
	if res.Pending == "" {
		res.Applied = true
		res.Restart = false
		res.Hot = true
		msg := "恢复完成，已在当前进程内热生效，无需重启服务。"
		res.Message = msg
		s.saveRestoreRecord(restoreRecord{Source: displayName, Protect: res.Protect, Status: "applied", Message: msg})
		return res, http.StatusOK, "", ""
	}
	res.Applied = false
	msg := "备份已校验，正在重启 Kernpad 以完成恢复，请稍候刷新页面。"
	mode, err := s.scheduleSelfRestart(s.healthURL())
	if err != nil {
		res.Restart = false
		msg = "备份已校验，将在下次启动时替换当前数据库。请手动重启 Kernpad。"
	} else {
		res.restartMode = mode
		res.Restart = true
	}
	res.Message = msg
	status := "applied"
	status = "pending_restart"
	s.saveRestoreRecord(restoreRecord{Source: displayName, Protect: res.Protect, Status: status, Message: msg})
	return res, http.StatusOK, "", ""
}

// reloadAfterHotRestore refreshes every in-memory cache/runtime that was built
// from the pre-restore database or files. Returning the process to service
// without a restart is safe because SQLite/MySQL/PostgreSQL logical restores
// and SQLite file restores all run inside one transaction.
func (s *Server) reloadAfterHotRestore(ctx context.Context) {
	_ = s.Store.ReloadSettings(ctx)
	if s.Themes != nil {
		_ = s.Themes.Reload()
	}
	if s.Plugins != nil {
		s.Plugins.ReloadEnabled(ctx)
	}
	if s.pageCache != nil {
		s.pageCache.purge()
		if ep, err := s.Store.BumpCacheEpoch(ctx); err == nil {
			s.pageCache.mu.Lock()
			s.pageCache.epoch = ep
			s.pageCache.epochAt = time.Now()
			s.pageCache.mu.Unlock()
		}
	}
}

func (s *Server) restoreSQLiteFile(ctx context.Context, plainPath, displayName string, res restoreResult) (restoreResult, int, string, string) {
	ro, err := sql.Open("sqlite", plainsqliteRO(plainPath))
	if err != nil {
		return res, http.StatusBadRequest, "bad_backup", "备份文件无法打开"
	}
	var n int
	err = ro.QueryRow(`SELECT COUNT(*) FROM kp_meta`).Scan(&n)
	ro.Close()
	if err != nil {
		return res, http.StatusBadRequest, "bad_backup", "备份文件不是有效的 Kernpad 数据库"
	}
	// Convert the snapshot into a logical dump and swap it in place inside one
	// transaction. This avoids writing restore.pending and restarting the
	// process, so HTTP requests keep being served while the database switches.
	tmp := filepath.Join(s.Cfg.DataDir, ".hot-restore-"+time.Now().Format("20060102-150405.000")+".kpjson")
	defer os.Remove(tmp)
	f, err := os.Create(tmp)
	if err != nil {
		return res, http.StatusInternalServerError, "restore_failed", err.Error()
	}
	gz := gzip.NewWriter(f)
	derr := db.DumpSQLiteFile(ctx, plainPath, gz)
	cerr := gz.Close()
	ferr := f.Close()
	if derr == nil && cerr != nil {
		derr = cerr
	}
	if derr == nil && ferr != nil {
		derr = ferr
	}
	if derr != nil {
		return res, http.StatusBadRequest, "bad_backup", "转换 SQLite 备份失败：" + derr.Error()
	}
	hot, status, code, msg := s.restoreLogicalFile(ctx, tmp, displayName, res)
	if code == "" {
		s.reloadAfterHotRestore(ctx)
	}
	return hot, status, code, msg
}

func (s *Server) restoreSQLiteToOther(ctx context.Context, dbPath, displayName string, res restoreResult) (restoreResult, int, string, string) {
	dumpPath := filepath.Join(s.Cfg.DataDir, "restore-logical-"+time.Now().Format("20060102-150405")+".kpjson")
	defer os.Remove(dumpPath)
	f, err := os.Create(dumpPath)
	if err != nil {
		return res, http.StatusInternalServerError, "restore_failed", err.Error()
	}
	gz := gzip.NewWriter(f)
	derr := db.DumpSQLiteFile(ctx, dbPath, gz)
	cerr := gz.Close()
	ferr := f.Close()
	if derr == nil && cerr != nil {
		derr = cerr
	}
	if derr == nil && ferr != nil {
		derr = ferr
	}
	if derr != nil {
		return res, http.StatusBadRequest, "bad_backup", "转换 SQLite 备份失败：" + derr.Error()
	}
	return s.restoreLogicalFile(ctx, dumpPath, displayName, res)
}

func (s *Server) restoreLogicalBackup(ctx context.Context, plainPath, displayName string, gzipped bool, res restoreResult) (restoreResult, int, string, string) {
	if !gzipped {
		return s.restoreLogicalFile(ctx, plainPath, displayName, res)
	}
	// .kpjson backups are gzip-compressed JSON; decryptRestoreSource leaves the
	// .kpjson suffix intact. Plain copies (from tests) may also be gzip.
	return s.restoreLogicalFile(ctx, plainPath, displayName, res)
}

func (s *Server) restoreLogicalFile(ctx context.Context, path, displayName string, res restoreResult) (restoreResult, int, string, string) {
	f, err := os.Open(path)
	if err != nil {
		return res, http.StatusBadRequest, "bad_backup", "备份文件无法打开"
	}
	defer f.Close()
	var reader io.Reader = f
	if gz, gerr := gzip.NewReader(f); gerr == nil {
		defer gz.Close()
		reader = gz
	} else {
		if _, serr := f.Seek(0, 0); serr != nil {
			return res, http.StatusBadRequest, "bad_backup", "备份文件已损坏"
		}
	}
	dump, err := s.DB.RestoreFromMigration(ctx, reader)
	if err != nil {
		return res, http.StatusBadRequest, "bad_backup", err.Error()
	}
	rows := 0
	for _, t := range dump.Tables {
		rows += len(t.Rows)
	}
	_ = s.Store.ReloadSettings(ctx)
	res.Tables = len(dump.Tables)
	res.Rows = rows
	if err := s.DB.QuickCheck(ctx); err != nil {
		return res, http.StatusBadRequest, "bad_backup", "恢复后数据库校验失败：" + err.Error()
	}
	s.reloadAfterHotRestore(ctx)
	return s.finishRestoreResult(res, displayName)
}

// restoreSiteBundleInternal applies a full-site bundle with safety checks,
// protection backup, cross-database support and directory rollback on failure.
func (s *Server) restoreSiteBundleInternal(ctx context.Context, plainPath, displayName, stamp string, res restoreResult) (restoreResult, int, string, string) {
	stage := filepath.Join(s.Cfg.DataDir, "restore-bundle-"+stamp)
	defer os.RemoveAll(stage)
	manifest, err := extractSiteBundle(plainPath, stage)
	if err != nil {
		return res, http.StatusBadRequest, "bad_backup", err.Error()
	}
	res.Manifest = manifest
	dbRel, ok := zipCleanPath(manifest.DBFile)
	if !ok || !strings.HasPrefix(dbRel, "database/") {
		return res, http.StatusBadRequest, "bad_backup", "整站包缺少数据库文件"
	}
	dbArchive := filepath.Join(stage, filepath.FromSlash(dbRel))
	if _, err := os.Stat(dbArchive); err != nil {
		return res, http.StatusBadRequest, "bad_backup", "整站包缺少数据库文件"
	}
	curSchema, _ := s.DB.SchemaVersion(ctx)
	if manifest.SchemaVersion > curSchema {
		return res, http.StatusBadRequest, "schema_mismatch",
			fmt.Sprintf("整站备份来自更新版本（结构版本 %d > 当前 %d），请先升级 Kernpad 再恢复", manifest.SchemaVersion, curSchema)
	}
	// Always restore the database in place. A SQLite snapshot is first
	// converted to a logical dump; logical restores are single-transaction, so
	// no pending restart marker is needed and the site stays online.
	var rerr error
	switch manifest.Driver {
	case "sqlite":
		ro, err := sql.Open("sqlite", plainsqliteRO(dbArchive))
		if err != nil {
			return res, http.StatusBadRequest, "bad_backup", "数据库文件无法打开"
		}
		var n int
		err = ro.QueryRow(`SELECT COUNT(*) FROM kp_meta`).Scan(&n)
		ro.Close()
		if err != nil {
			return res, http.StatusBadRequest, "bad_backup", "备份中的数据库不是有效的 Kernpad 数据库"
		}
		tmp := filepath.Join(s.Cfg.DataDir, "restore-cross-"+stamp+".kpjson")
		defer os.Remove(tmp)
		f, err := os.Create(tmp)
		if err != nil {
			return res, http.StatusInternalServerError, "restore_failed", err.Error()
		}
		gz := gzip.NewWriter(f)
		derr := db.DumpSQLiteFile(ctx, dbArchive, gz)
		cerr := gz.Close()
		ferr := f.Close()
		if derr == nil && cerr != nil {
			derr = cerr
		}
		if derr == nil && ferr != nil {
			derr = ferr
		}
		if derr != nil {
			return res, http.StatusBadRequest, "bad_backup", "转换 SQLite 备份失败：" + derr.Error()
		}
		rf, err := os.Open(tmp)
		if err != nil {
			return res, http.StatusInternalServerError, "restore_failed", err.Error()
		}
		rgz, gerr := gzip.NewReader(rf)
		if gerr != nil {
			rf.Close()
			return res, http.StatusBadRequest, "bad_backup", gerr.Error()
		}
		_, rerr = s.DB.RestoreFromMigration(ctx, rgz)
		rgz.Close()
		rf.Close()
	default:
		f, err := os.Open(dbArchive)
		if err != nil {
			return res, http.StatusBadRequest, "bad_backup", "无法打开数据库备份"
		}
		gz, gerr := gzip.NewReader(f)
		if gerr != nil {
			f.Close()
			return res, http.StatusBadRequest, "bad_backup", "数据库备份损坏：" + gerr.Error()
		}
		if manifest.Driver == string(s.DB.D.Driver) && manifest.SchemaVersion == curSchema {
			_, rerr = s.DB.RestoreFrom(ctx, gz)
		} else {
			_, rerr = s.DB.RestoreFromMigration(ctx, gz)
		}
		gz.Close()
		f.Close()
	}
	if rerr != nil {
		return res, http.StatusBadRequest, "bad_backup", rerr.Error()
	}
	if err := s.DB.QuickCheck(ctx); err != nil {
		return res, http.StatusBadRequest, "bad_backup", "恢复后数据库校验失败：" + err.Error()
	}
	_ = s.Store.ReloadSettings(ctx)
	applied := []string{}
	rollbackDirs := func() {
		for _, pair := range [][2]string{{"media", s.Cfg.MediaDir}, {"themes", s.Cfg.ThemeDir}, {"plugins", s.Cfg.PluginDir}} {
			old := pair[1] + ".before-restore-" + stamp
			if _, err := os.Stat(old); err == nil {
				_ = os.RemoveAll(pair[1])
				_ = os.Rename(old, pair[1])
			}
		}
	}
	for _, pair := range [][2]string{{"media", s.Cfg.MediaDir}, {"themes", s.Cfg.ThemeDir}, {"plugins", s.Cfg.PluginDir}} {
		src := filepath.Join(stage, pair[0])
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := replaceDirWithStage(src, pair[1], stamp); err != nil {
			rollbackDirs()
			return res, http.StatusInternalServerError, "restore_failed", pair[0] + " 恢复失败：" + err.Error()
		}
		applied = append(applied, pair[0])
	}
	if n, serr := s.restoreS3MediaFromStage(ctx, stage); serr != nil {
		rollbackDirs()
		return res, http.StatusInternalServerError, "restore_failed", "对象存储媒体恢复失败：" + serr.Error()
	} else if n > 0 {
		res.S3MediaFiles = n
	}
	// Swap the settings key only after database/directories succeeded; keep a
	// copy of the old key under data for manual recovery.
	if keyData, kerr := os.ReadFile(filepath.Join(stage, "settings.key")); kerr == nil && len(keyData) == 32 {
		if keyFile := s.Store.SettingsKeyFile(); keyFile != "" {
			if old, rerr := os.ReadFile(keyFile); rerr == nil && len(old) == 32 {
				_ = writeFileAtomic(filepath.Join(s.Cfg.DataDir, "settings.key.before-restore-"+stamp), old, 0o600)
			}
			tmpKey := keyFile + ".restore-tmp"
			if werr := os.WriteFile(tmpKey, keyData, 0o600); werr == nil {
				if rerr := os.Rename(tmpKey, keyFile); rerr != nil {
					_ = os.Remove(tmpKey)
				} else {
					_ = s.Store.SetDataDir(s.Cfg.DataDir)
				}
			}
		}
	}
	res.Directories = applied
	s.reloadAfterHotRestore(ctx)
	return s.finishRestoreResult(res, displayName)
}

func (s *Server) restoreLastProtectionDB(ctx context.Context, protectName string) error {
	if protectName == "" {
		return errors.New("no protection backup")
	}
	src := filepath.Join(s.backupDir(), filepath.Base(protectName))
	stage := filepath.Join(s.Cfg.DataDir, "rollback-db-"+time.Now().Format("20060102-150405"))
	defer os.RemoveAll(stage)
	manifest, err := extractSiteBundle(src, stage)
	if err != nil {
		return err
	}
	if manifest.Driver != string(s.DB.D.Driver) {
		return errors.New("protection driver mismatch")
	}
	dbArchive := filepath.Join(stage, filepath.FromSlash(manifest.DBFile))
	if manifest.Driver == "sqlite" {
		// SQLite swaps happen on restart; copy into a pending marker.
		restoreName := "restore-rollback-" + time.Now().Format("20060102-150405") + ".db"
		if err := copyFile(dbArchive, filepath.Join(s.backupDir(), restoreName)); err != nil {
			return err
		}
		return writeFileAtomic(filepath.Join(s.Cfg.DataDir, "restore.pending"), []byte(restoreName), 0o644)
	}
	f, err := os.Open(dbArchive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	_, err = s.DB.RestoreFrom(ctx, gz)
	return err
}

func (s *Server) cleanupRestoreArtifacts(ctx context.Context) int {
	days, _ := strconv.Atoi(s.Store.Settings(ctx)["ops.restore_keep_days"])
	if days <= 0 {
		days = 7
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	removed := 0
	dir := s.backupDir()
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			name := e.Name()
			old := false
			if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
				old = true
			}
			if strings.HasPrefix(name, ".tmp-") || strings.HasPrefix(name, "restore-") && old {
				if e.IsDir() {
					_ = os.RemoveAll(filepath.Join(dir, name))
				} else {
					_ = os.Remove(filepath.Join(dir, name))
				}
				removed++
			}
		}
	}
	for _, base := range []string{s.Cfg.MediaDir, s.Cfg.ThemeDir, s.Cfg.PluginDir} {
		parent := filepath.Dir(base)
		prefix := filepath.Base(base) + ".before-restore-"
		if entries, err := os.ReadDir(parent); err == nil {
			for _, e := range entries {
				if !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
					continue
				}
				if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
					_ = os.RemoveAll(filepath.Join(parent, e.Name()))
					removed++
				}
			}
		}
	}
	if entries, err := os.ReadDir(s.Cfg.DataDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "settings.key.before-restore-") {
				if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
					_ = os.Remove(filepath.Join(s.Cfg.DataDir, e.Name()))
					removed++
				}
			}
		}
	}
	return removed
}

func plainsqliteRO(path string) string {
	return path + "?mode=ro"
}
