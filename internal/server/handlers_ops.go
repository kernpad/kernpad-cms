package server

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/db"
	"kernpad/internal/media"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func (s *Server) apiDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := userFrom(r)
	counts := map[string]int{}
	if c, err := s.Store.ContentCounts(ctx); err == nil {
		for k, v := range c {
			counts[k] = v
		}
	}
	// Dashboard tiles expect totals plus per-status values.
	if tc, err := s.Store.TypeStatusCounts(ctx); err == nil {
		posts, pages, published, drafts, scheduled, postsPub := 0, 0, 0, 0, 0, 0
		for k, v := range tc {
			switch k {
			case "post:draft":
				posts += v
				drafts += v
			case "post:scheduled":
				posts += v
				scheduled += v
			case "post:published":
				posts += v
				published += v
				postsPub += v
			case "post:archived", "post:trash":
				posts += v
			case "page:draft":
				pages += v
				drafts += v
			case "page:published":
				pages += v
				published += v
			case "page:archived", "page:trash", "page:scheduled":
				pages += v
			}
		}
		counts["posts"], counts["pages"] = posts, pages
		counts["published"], counts["drafts"], counts["scheduled"] = published, drafts, scheduled
		counts["posts_published"] = postsPub
	}
	counts["media"], _ = s.Store.CountMedia(ctx)
	counts["users"], _ = s.Store.CountUsers(ctx)
	counts["comments_pending"], _ = s.Store.CountComments(ctx, "pending")
	counts["plugins"], _ = s.Store.CountPlugins(ctx)

	f := store.ContentFilter{Page: 1, Size: 6, Sort: "updated"}
	if !canViewDrafts(u) {
		f.Status = model.ContentPublished
	}
	recent, _, _ := s.Store.ListContent(ctx, f)
	for _, c := range recent {
		if c.CoverMediaID != "" {
			c.CoverURL = s.Store.MediaURL(ctx, c.CoverMediaID)
		}
	}
	activity, _, _ := s.Store.ListAudit(ctx, store.AuditFilter{Page: 1, Size: 8})
	dbSize := int64(0)
	if st, err := os.Stat(s.Cfg.DBPath); err == nil {
		dbSize = st.Size()
	}
	mediaSize, _ := s.Store.MediaSize(ctx)
	writeJSON(w, http.StatusOK, map[string]any{
		"counts":   counts,
		"recent":   recent,
		"activity": activity,
		"health": map[string]any{
			"db_size": dbSize, "media_size": mediaSize,
			"uptime_seconds": int64(time.Since(s.StartedAt).Seconds()),
			"version":        s.Version, "go_version": runtime.Version(),
		},
	})
}

func (s *Server) apiOpsHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	schema, _ := s.DB.SchemaVersion(ctx)
	files, _ := s.Store.CountMedia(ctx)
	mediaSize, _ := s.Store.MediaSize(ctx)
	dbSize := int64(0)
	if st, err := os.Stat(s.Cfg.DBPath); err == nil {
		dbSize = st.Size()
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	status := "ok"
	if err := s.DB.PingContext(ctx); err != nil {
		status = "degraded"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": status, "db": status, "schema_version": schema,
		"uptime_seconds": int64(time.Since(s.StartedAt).Seconds()),
		"go_version":     runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		"memory_mb": int64(mem.Alloc / (1 << 20)), "media_files": files, "media_size": mediaSize,
		"db_size":      dbSize,
		"plugins":      s.Plugins != nil,
		"ffmpeg":       media.FFmpegAvailable(),
		"dependencies": s.dependencyChecks(ctx),
	})
}

func (s *Server) apiAuditList(w http.ResponseWriter, r *http.Request) {
	page, size := pageParams(r, 30)
	items, total, err := s.Store.ListAudit(r.Context(), store.AuditFilter{
		Action: qStr(r, "action"), Query: qStr(r, "q"), Page: page, Size: size,
	})
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "page_size": size})
}

func (s *Server) apiJobsList(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListJobs(r.Context(), 100)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiJobRetry(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.RetryJob(r.Context(), chi.URLParam(r, "id")); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- backups ---

func (s *Server) backupDir() string {
	dir := s.Cfg.BackupDir
	if dir == "" {
		dir = filepath.Join(s.Cfg.DataDir, "backups")
	}
	_ = ensureDir(dir)
	return dir
}

func (s *Server) apiBackupCreate(w http.ResponseWriter, r *http.Request) {
	name, size, encrypted, err := s.createBackup(r.Context())
	if err != nil {
		if errors.Is(err, db.ErrBackupUnsupported) {
			writeError(w, http.StatusBadRequest, "backup_unsupported", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "backup_failed", "备份失败："+err.Error())
		return
	}
	s.audit(r, "backup.create", "backup", name, "创建备份 "+humanBytes(size))
	// Refresh the audit chain anchor alongside every backup.
	if _, aerr := s.writeAuditAnchor(r.Context(), "backup:"+name); aerr != nil {
		s.Logger.Warn("audit anchor failed", "err", aerr)
	}
	// Manual backups trim archives with the same policy as the scheduler.
	keep, _ := strconv.Atoi(s.Store.Settings(r.Context())["ops.backup_keep"])
	if keep <= 0 {
		keep = 7
	}
	s.pruneBackups(keep)
	s.uploadBackupToWebDAV(context.Background(), name)
	s.Store.NotifyRoles(r.Context(), []string{"owner", "admin"}, "backup", "备份完成",
		name+"（"+humanBytes(size)+"）已写入备份目录", "/admin/ops?tab=backup")
	writeJSON(w, http.StatusOK, map[string]any{"file": name, "size": size, "encrypted": encrypted, "created_at": time.Now()})
}

// createBackup writes a consistent backup into the backup directory. SQLite is
// copied with VACUUM INTO; MySQL/PostgreSQL use a portable logical dump
// (.kpjson, gzip) that the same binary can restore without native tools.
func (s *Server) createBackup(ctx context.Context) (string, int64, bool, error) {
	if s.Store.Settings(ctx)["ops.backup_site"] != "0" {
		return s.createSiteBackup(ctx)
	}
	dir := s.backupDir()
	stamp := time.Now().Format("20060102-150405")
	pass := s.Store.Settings(ctx)["ops.backup_passphrase"]
	encrypted := pass != "" && s.Store.Settings(ctx)["ops.backup_encrypt"] != "0"

	var tmp, name string
	if s.DB.IsSQLite() {
		tmp = filepath.Join(dir, ".tmp-"+stamp+".db")
		name = "kernpad-" + stamp + ".db"
		_ = os.Remove(tmp)
		if err := s.DB.BackupTo(ctx, tmp); err != nil {
			return "", 0, false, err
		}
	} else {
		tmp = filepath.Join(dir, ".tmp-"+stamp+".kpjson")
		name = "kernpad-" + stamp + ".kpjson"
		_ = os.Remove(tmp)
		f, err := os.Create(tmp)
		if err != nil {
			return "", 0, false, err
		}
		gz := gzip.NewWriter(f)
		dumpErr := s.DB.DumpTo(ctx, gz)
		closeErr := gz.Close()
		if err := f.Close(); err == nil && dumpErr == nil {
			dumpErr = closeErr
		}
		if dumpErr != nil {
			_ = os.Remove(tmp)
			return "", 0, false, dumpErr
		}
	}
	defer os.Remove(tmp)
	if encrypted {
		name += ".enc"
		target := filepath.Join(dir, name)
		if err := encryptFile(tmp, target, pass); err != nil {
			return "", 0, false, err
		}
	} else if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		return "", 0, false, err
	}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return "", 0, false, err
	}
	// Settings secrets are encrypted with data/settings.key. Keep a companion
	// copy beside the backup so a restore onto a fresh installation still
	// decrypts them; it is never sent to remote object storage.
	if keyFile := s.Store.SettingsKeyFile(); keyFile != "" {
		if keyData, kerr := os.ReadFile(keyFile); kerr == nil && len(keyData) > 0 {
			_ = os.WriteFile(filepath.Join(dir, name+".settings.key"), keyData, 0o600)
		}
	}
	s.emit("backup.created", map[string]any{"file": name, "size": st.Size(), "encrypted": encrypted})
	if mirror := strings.TrimSpace(s.Store.Settings(ctx)["ops.backup_mirror"]); mirror != "" {
		if dst, err := mirrorBackup(filepath.Join(dir, name), mirror, name); err != nil {
			s.Logger.Warn("backup mirror failed", "dir", mirror, "err", err)
		} else {
			s.emit("backup.mirrored", map[string]any{"file": name, "mirror": dst})
		}
	}
	s.uploadBackupRemote(ctx, filepath.Join(dir, name), name)
	return name, st.Size(), encrypted, nil
}

type backupItem struct {
	File      string    `json:"file"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	Encrypted bool      `json:"encrypted"`
	Site      bool      `json:"site"`
}

func (s *Server) apiBackupList(w http.ResponseWriter, r *http.Request) {
	dir := s.backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []backupItem{}})
		return
	}
	items := make([]backupItem, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if !isBackupFileName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, backupItem{File: name, Size: info.Size(), CreatedAt: info.ModTime(),
			Encrypted: strings.HasSuffix(name, ".enc"), Site: isSiteBundleName(name)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// apiBackupRestore restores a logical dump in place (MySQL/PostgreSQL) or
// schedules a SQLite file swap for the next start.
func (s *Server) apiBackupRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File        string `json:"file"`
		Passphrase  string `json:"passphrase"`
		SkipProtect bool   `json:"skip_protect"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	reqFile := strings.TrimSpace(req.File)
	name := filepath.Base(reqFile)
	if name == "" || !isBackupFileName(name) {
		writeError(w, http.StatusBadRequest, "bad_file", "备份文件名不正确")
		return
	}
	src := filepath.Join(s.backupDir(), name)
	if strings.HasPrefix(filepath.ToSlash(reqFile), "restore-points/") {
		src = filepath.Join(s.restorePointsDir(), name)
	} else if strings.HasPrefix(filepath.ToSlash(reqFile), "pitr/") {
		src = filepath.Join(s.pitrDir(), name)
	}
	if _, err := os.Stat(src); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "找不到该备份文件")
		return
	}
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	plainPath, cleanup, err := s.decryptRestoreSource(src, name, strings.TrimSpace(req.Passphrase))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_backup", err.Error())
		return
	}
	defer cleanup()
	res, status, code, msg := s.restoreAnyBackup(r.Context(), plainPath, name, !req.SkipProtect)
	if code != "" {
		writeError(w, status, code, msg)
		return
	}
	// Restore companion settings key for DB-only backups (site bundles carry it
	// inside the archive and already wrote it).
	if !isSiteBundleName(name) {
		if keyData, kerr := os.ReadFile(src + ".settings.key"); kerr == nil && len(keyData) == 32 {
			if keyFile := s.Store.SettingsKeyFile(); keyFile != "" {
				tmpKey := keyFile + ".restore-tmp"
				if werr := os.WriteFile(tmpKey, keyData, 0o600); werr == nil {
					if rerr := os.Rename(tmpKey, keyFile); rerr == nil {
						_ = s.Store.SetDataDir(s.Cfg.DataDir)
						s.audit(r, "backup.settings_key", "backup", name, "已附带恢复设置加密密钥")
					} else {
						_ = os.Remove(tmpKey)
					}
				}
			}
		}
	}
	action := "backup.restore"
	if isSiteBundleName(name) {
		action = "backup.restore_site"
	}
	s.audit(r, action, "backup", name, "恢复备份（保护备份："+res.Protect+"）")
	s.Store.NotifyRoles(r.Context(), []string{"owner", "admin"}, "backup", "备份恢复",
		name+" 已恢复（保护备份："+res.Protect+"）", "/admin/ops?tab=backup")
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

func (s *Server) apiLogs(w http.ResponseWriter, r *http.Request) {
	items := []string{}
	if s.LogRing != nil {
		items = s.LogRing()
	}
	if len(items) == 0 {
		items = []string{"暂无缓冲日志；完整日志输出在启动终端。"}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiDBInfo(w http.ResponseWriter, r *http.Request) {
	tables := []map[string]any{}
	names, err := s.DB.TableNames(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, name := range names {
		n, _ := s.DB.CountRows(r.Context(), name)
		tables = append(tables, map[string]any{"name": name, "rows": n})
	}
	size := int64(0)
	if st, err := os.Stat(s.Cfg.DBPath); err == nil {
		size = st.Size()
	}
	schema, _ := s.DB.SchemaVersion(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"path": s.Cfg.DBPath, "size": size, "schema_version": schema, "tables": tables,
		"driver": string(s.DB.D.Driver),
	})
}

func (s *Server) apiOptimize(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.Optimize(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "optimize_failed", "整理数据库失败："+err.Error())
		return
	}
	_ = s.Store.ReloadSettings(r.Context())
	s.audit(r, "ops.optimize", "db", "", "OPTIMIZE/VACUUM + ANALYZE")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiCacheClear(w http.ResponseWriter, r *http.Request) {
	_ = s.Store.ReloadSettings(r.Context())
	_ = s.Store.SetSettings(r.Context(), map[string]string{"cache.busted_at": store.Now()})
	if s.pageCache != nil {
		s.pageCache.purge()
		if ep, err := s.Store.BumpCacheEpoch(r.Context()); err == nil {
			s.pageCache.mu.Lock()
			s.pageCache.epoch = ep
			s.pageCache.epochAt = time.Now()
			s.pageCache.mu.Unlock()
		}
	}
	_ = s.Store.PurgeSharedPages(r.Context())
	_, _ = s.Store.CleanupSharedPages(r.Context(), time.Now().Unix())
	s.audit(r, "ops.cache_clear", "cache", "", "清理缓存")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- export / import ---

type exportBundle struct {
	Version    string            `json:"version"`
	ExportedAt time.Time         `json:"exported_at"`
	Site       map[string]string `json:"site"`
	Settings   map[string]string `json:"settings"`
	Content    []*model.Content  `json:"content"`
	Taxonomy   []model.Taxonomy  `json:"taxonomy"`
}

func (s *Server) apiExport(w http.ResponseWriter, r *http.Request) {
	bundle := exportBundle{Version: s.Version, ExportedAt: time.Now().UTC()}
	st := s.Store.Settings(r.Context())
	bundle.Site = map[string]string{"title": st["site.title"], "url": st["site.url"]}
	bundle.Settings = st
	items, _, err := s.Store.ListContent(r.Context(), store.ContentFilter{Page: 1, Size: 10000, IncludeTrash: false})
	if err != nil {
		storeErr(w, err)
		return
	}
	bundle.Content = items
	for _, kind := range []string{"category", "tag", "series"} {
		if ts, err := s.Store.ListTaxonomy(r.Context(), kind, false); err == nil {
			bundle.Taxonomy = append(bundle.Taxonomy, ts...)
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kernpad-export-`+time.Now().Format("20060102")+`.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(bundle)
	s.audit(r, "data.export", "site", "", "导出站点数据")
}

type importReq struct {
	Content  []*model.Content `json:"content"`
	Taxonomy []model.Taxonomy `json:"taxonomy"`
}

func (s *Server) apiImport(w http.ResponseWriter, r *http.Request) {
	var req importReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.Content) > 5000 {
		writeError(w, http.StatusBadRequest, "too_many", "一次最多导入 5000 条内容")
		return
	}
	u := userFrom(r)
	created, skipped := 0, 0
	for _, t := range req.Taxonomy {
		if t.Kind != "category" && t.Kind != "tag" && t.Kind != "series" {
			continue
		}
		if _, err := s.Store.TaxonomyBySlug(r.Context(), t.Kind, t.Slug); err == nil {
			continue
		}
		nt := &model.Taxonomy{Kind: t.Kind, Name: t.Name, Slug: t.Slug, Description: t.Description, SortOrder: t.SortOrder}
		_ = s.Store.CreateTaxonomy(r.Context(), nt)
	}
	for _, c := range req.Content {
		if c == nil || strings.TrimSpace(c.Title) == "" {
			continue
		}
		if c.Type != "post" && c.Type != "page" {
			c.Type = "post"
		}
		if c.Status != model.ContentDraft && c.Status != model.ContentPublished {
			c.Status = model.ContentDraft
		}
		nc := &model.Content{Type: c.Type, Title: c.Title, Slug: c.Slug, ContentRaw: c.ContentRaw,
			Excerpt: c.Excerpt, Status: model.ContentDraft, AuthorID: u.ID, Template: c.Template,
			SEOTitle: c.SEOTitle, SEODescription: c.SEODescription}
		s.fillContentDerived(r.Context(), nc)
		if err := s.Store.CreateContent(r.Context(), nc); err != nil {
			skipped++
			continue
		}
		if c.Status == model.ContentPublished {
			_ = s.Store.SetContentStatus(r.Context(), nc.ID, model.ContentPublished)
		}
		created++
	}
	s.audit(r, "data.import", "site", "", fmt.Sprintf("导入 %d 条内容，跳过 %d 条", created, skipped))
	writeJSON(w, http.StatusOK, map[string]int{"created": created, "skipped": skipped})
}

var _ = context.Background

// runScheduledBackup creates a backup when ops.backup_interval_hours has
// elapsed and trims old archives down to ops.backup_keep.
func (s *Server) runScheduledBackup(ctx context.Context) {
	st := s.Store.Settings(ctx)
	hours, _ := strconv.Atoi(st["ops.backup_interval_hours"])
	if hours <= 0 {
		return
	}
	dir := s.backupDir()
	latest := time.Time{}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !isBackupFileName(name) {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		}
	}
	if !latest.IsZero() && time.Since(latest) < time.Duration(hours)*time.Hour {
		return
	}
	name, size, encrypted, err := s.createBackup(ctx)
	if err != nil {
		s.Logger.Warn("scheduled backup failed", "err", err)
		return
	}
	s.Logger.Info("scheduled backup created", "file", name, "size", size, "encrypted", encrypted)
	keep, _ := strconv.Atoi(st["ops.backup_keep"])
	if keep <= 0 {
		keep = 7
	}
	s.pruneBackups(keep)
	s.uploadBackupToWebDAV(context.Background(), name)
}

// pruneBackups keeps the newest n archives (and, when ops.backup_keep_days is
// set, drops archives older than that many days). Mirrored copies created by
// ops.backup_mirror are removed alongside the originals.
func (s *Server) pruneBackups(keep int) {
	dir := s.backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	days := 0
	if v := s.Store.Settings(context.Background())["ops.backup_keep_days"]; v != "" {
		days, _ = strconv.Atoi(v)
	}
	mirror := strings.TrimSpace(s.Store.Settings(context.Background())["ops.backup_mirror"])
	cutoff := time.Time{}
	if days > 0 {
		cutoff = time.Now().AddDate(0, 0, -days)
	}
	type item struct {
		name string
		at   time.Time
	}
	var items []item
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".db") || strings.HasSuffix(name, ".db.enc") || strings.HasSuffix(name, ".kpjson")) {
			continue
		}
		if info, err := e.Info(); err == nil {
			items = append(items, item{name, info.ModTime()})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].at.After(items[j].at) })
	for i, it := range items {
		tooOld := !cutoff.IsZero() && it.at.Before(cutoff)
		if i < keep && !tooOld {
			continue
		}
		_ = os.Remove(filepath.Join(dir, it.name))
		if mirror != "" {
			_ = os.Remove(filepath.Join(mirror, it.name))
		}
	}
}
