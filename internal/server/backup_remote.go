package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kernpad/internal/storage"
)

// uploadBackupRemote copies a finished backup into the S3-compatible bucket and
// applies the retention policy. Failures are logged, never fatal.
func (s *Server) uploadBackupRemote(ctx context.Context, local, name string) {
	if err := s.uploadBackupRemoteOnce(ctx, local, name); err != nil {
		s.Logger.Warn("remote backup upload failed", "file", name, "err", err)
		if _, e := s.Store.EnqueueCompensation(ctx, "backup.remote", name); e != nil {
			s.Logger.Warn("enqueue remote backup compensation failed", "err", e)
		}
	}
}

// uploadBackupRemoteOnce uploads one backup to object storage without queueing
// a compensation task. It is reused by the compensation worker.
func (s *Server) uploadBackupRemoteOnce(ctx context.Context, local, name string) error {
	st := s.Store.Settings(ctx)
	if st["backup.remote"] != "1" {
		return nil
	}
	cfg := storage.FromSettings(st)
	if !cfg.Ready() {
		s.Logger.Warn("remote backup skipped: object storage not configured")
		return nil
	}
	prefix := strings.TrimSpace(st["backup.prefix"])
	if prefix == "" {
		prefix = "backups/kernpad"
	}
	key := storage.BackupKey(prefix, name)
	if err := cfg.PutFile(ctx, key, "application/octet-stream", local); err != nil {
		return err
	}
	s.emit("backup.uploaded", map[string]any{"file": name, "key": key})
	keep := 7
	if v := strings.TrimSpace(st["backup.keep_remote"]); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			keep = n
		}
	}
	if removed, err := cfg.Retention(ctx, storage.BackupKey(prefix, ""), keep); err != nil {
		s.Logger.Warn("remote backup retention failed", "err", err)
	} else if len(removed) > 0 {
		s.Logger.Info("remote backup retention", "removed", len(removed))
	}
	return nil
}

// previewBackupFile inspects a backup file without touching the live database.
// It returns (payload, errorCode, errorMessage).
func (s *Server) previewBackupFile(ctx context.Context, path, name string) (map[string]any, string, string) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, "not_found", "备份不存在"
	}
	if st.IsDir() {
		return nil, "invalid_file", "不是备份文件"
	}
	if st.Size() > 16<<30 {
		return nil, "too_large", "备份文件超过 16GB，无法预览"
	}
	driver := string(s.DB.D.Driver)
	ver, err := s.DB.SchemaVersion(ctx)
	if err != nil {
		return nil, "version_failed", err.Error()
	}
	if strings.HasSuffix(name, ".db") || strings.HasSuffix(name, ".db.enc") {
		willConvert := driver != "sqlite"
		note := ""
		if willConvert {
			note = "SQLite 文件备份；恢复时会自动转换为当前数据库"
		}
		return map[string]any{
			"file": name, "type": "sqlite-file", "driver": "sqlite", "schema": ver,
			"created_at": st.ModTime(), "compatible": true, "will_convert": willConvert,
			"note": note, "reason": "", "tables": []any{}, "total_rows": 0,
		}, "", ""
	}
	work := path
	if strings.HasSuffix(name, ".enc") {
		pass := s.Store.Settings(ctx)["ops.backup_passphrase"]
		if pass == "" {
			return nil, "passphrase_required", "该备份已加密，请先在设置中配置备份口令"
		}
		tmp := path + ".preview-" + fmt.Sprint(time.Now().UnixNano())
		if err := decryptFile(path, tmp, pass); err != nil {
			return nil, "decrypt_failed", "解密失败：" + err.Error()
		}
		defer os.Remove(tmp)
		work = tmp
	}
	if isSiteBundleName(name) {
		payload, code, msg := previewSiteBundle(work, name, driver, ver)
		return payload, code, msg
	}
	return s.previewLogical(ctx, work, name, driver, ver)
}

// apiBackupDrill downloads a remote backup, verifies it and returns the same
// report as a local preview. Nothing is restored.
func (s *Server) apiBackupDrill(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" || strings.Contains(key, "..") {
		writeError(w, http.StatusBadRequest, "invalid_key", "对象 key 不合法")
		return
	}
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_disabled", "对象存储未配置")
		return
	}
	data, _, err := cfg.GetObject(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusBadGateway, "download_failed", "下载备份失败："+err.Error())
		return
	}
	if int64(len(data)) > 1<<30 {
		writeError(w, http.StatusBadRequest, "too_large", "远端备份超过 1GB")
		return
	}
	name := filepath.Base(key)
	tmp := filepath.Join(s.backupDir(), ".drill-"+fmt.Sprint(time.Now().UnixNano())+"-"+name)
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "temp_failed", err.Error())
		return
	}
	defer os.Remove(tmp)
	payload, code, msg := s.previewBackupFile(r.Context(), tmp, name)
	if code != "" {
		writeError(w, http.StatusBadRequest, code, msg)
		return
	}
	payload["drill"] = true
	payload["source"] = "remote"
	payload["key"] = key
	s.audit(r, "backup.drill", "backup", name, "远端恢复演练 "+key)
	writeJSON(w, http.StatusOK, payload)
}

// apiBackupRemoteList lists backups stored in the object storage bucket.
func (s *Server) apiBackupRemoteList(w http.ResponseWriter, r *http.Request) {
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_disabled", "对象存储未配置")
		return
	}
	st := s.Store.Settings(r.Context())
	prefix := strings.TrimSpace(st["backup.prefix"])
	if prefix == "" {
		prefix = "backups/kernpad"
	}
	objs, err := cfg.List(r.Context(), storage.BackupKey(prefix, ""))
	if err != nil {
		writeError(w, http.StatusBadGateway, "list_failed", "读取远端备份失败："+err.Error())
		return
	}
	items := make([]map[string]any, 0, len(objs))
	for _, o := range objs {
		name := filepath.Base(o.Key)
		if !isBackupFileName(name) {
			continue
		}
		items = append(items, map[string]any{
			"key": o.Key, "name": name, "size": o.Size, "last_modified": o.LastModified,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "prefix": prefix, "count": len(items)})
}

// apiBackupRemoteFetch downloads a remote backup into the local backup dir so
// it can be restored through the normal restore flow.
func (s *Server) apiBackupRemoteFetch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "请求格式错误")
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" || strings.Contains(key, "..") || strings.HasPrefix(key, "/") {
		writeError(w, http.StatusBadRequest, "invalid_key", "对象 key 不合法")
		return
	}
	cfg := s.storageConfig(r)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "storage_disabled", "对象存储未配置")
		return
	}
	data, _, err := cfg.GetObject(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusBadGateway, "download_failed", "下载备份失败："+err.Error())
		return
	}
	if int64(len(data)) > 1<<30 {
		writeError(w, http.StatusBadRequest, "too_large", "远端备份超过 1GB")
		return
	}
	name := filepath.Base(key)
	if !isBackupFileName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "不是可识别的备份文件")
		return
	}
	dest := filepath.Join(s.backupDir(), name)
	tmp := dest + ".part-" + fmt.Sprint(time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "write_failed", err.Error())
		return
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, "write_failed", err.Error())
		return
	}
	s.audit(r, "backup.remote_fetch", "backup", name, "从对象存储载入备份 "+key)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file": name, "size": int64(len(data))})
}
