package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/webdav"
)

// webdavClient builds a client from settings; nil when WebDAV is not configured.
func (s *Server) webdavClient(ctx context.Context) *webdav.Client {
	st := s.Store.Settings(ctx)
	base := strings.TrimSpace(st["backup.webdav_url"])
	if base == "" {
		return nil
	}
	return webdav.New(base, st["backup.webdav_user"], st["backup.webdav_pass"])
}

func (s *Server) webdavRel(name string) string {
	st := s.Store.Settings(context.Background())
	dir := strings.TrimSpace(st["backup.webdav_dir"])
	if dir == "" {
		dir = "kernpad"
	}
	return path.Join(strings.Trim(dir, "/"), name)
}

func (s *Server) webdavDir(ctx context.Context) string {
	st := s.Store.Settings(ctx)
	dir := strings.TrimSpace(st["backup.webdav_dir"])
	if dir == "" {
		dir = "kernpad"
	}
	return strings.Trim(dir, "/")
}

// uploadBackupToWebDAV copies a finished archive to the configured remote
// collection, verifies it, then prunes old remote copies. Failures are logged
// and surfaced as a notification but never fail the local backup.
func (s *Server) uploadBackupToWebDAV(ctx context.Context, file string) {
	_ = s.uploadBackupToWebDAVQ(ctx, file, true)
}

// uploadBackupToWebDAVQ performs the upload. When queue is true, failures are
// added to the compensation queue for retry.
func (s *Server) uploadBackupToWebDAVQ(ctx context.Context, file string, queue bool) error {
	c := s.webdavClient(ctx)
	if c == nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(s.backupDir(), file))
	if err != nil {
		s.Logger.Warn("webdav backup read failed", "file", file, "err", err)
		if queue {
			_, _ = s.Store.EnqueueCompensation(ctx, "backup.webdav", file)
		}
		return err
	}
	rel := s.webdavRel(file)
	if err := c.Put(ctx, rel, data); err != nil {
		s.webdavFail(ctx, file, err, queue)
		return err
	}
	// Size check is cheap and catches truncated uploads.
	if size, _, err := c.Stat(ctx, rel); err != nil {
		err = fmt.Errorf("无法校验远端文件：%w", err)
		s.webdavFail(ctx, file, err, queue)
		return err
	} else if size != int64(len(data)) {
		err = fmt.Errorf("远端大小不一致：本地 %d 字节，远端 %d 字节", len(data), size)
		s.webdavFail(ctx, file, err, queue)
		return err
	}
	st := s.Store.Settings(ctx)
	if st["backup.webdav_verify_hash"] == "1" {
		remote, err := c.Get(ctx, rel)
		if err != nil {
			err = fmt.Errorf("无法下载校验：%w", err)
			s.webdavFail(ctx, file, err, queue)
			return err
		}
		local := sha256.Sum256(data)
		got := sha256.Sum256(remote)
		if local != got {
			err = fmt.Errorf("远端 SHA-256 不一致：本地 %s，远端 %s", hex.EncodeToString(local[:8]), hex.EncodeToString(got[:8]))
			s.webdavFail(ctx, file, err, queue)
			return err
		}
	}
	s.Logger.Info("backup uploaded to webdav", "file", file, "bytes", len(data))

	// Remote retention: count + age.
	keep := webdavAtoi(st["backup.keep_remote"], 2)
	keepDays := webdavAtoi(st["backup.keep_remote_days"], 0)
	files, err := c.List(ctx, s.webdavDir(ctx))
	if err != nil {
		s.Logger.Warn("webdav list failed", "err", err)
		return nil
	}
	for _, name := range webdav.Prune(files, keep, keepDays, time.Now()) {
		if err := c.Delete(ctx, s.webdavRel(name)); err != nil {
			s.Logger.Warn("webdav prune failed", "file", name, "err", err)
			continue
		}
		s.Logger.Info("webdav pruned", "file", name)
	}
	return nil
}

func (s *Server) webdavFail(ctx context.Context, file string, err error, queue bool) {
	s.webdavAlert(ctx, file, err)
	if queue {
		if _, e := s.Store.EnqueueCompensation(ctx, "backup.webdav", file); e != nil {
			s.Logger.Warn("enqueue webdav backup compensation failed", "err", e)
		}
	}
}

func (s *Server) webdavAlert(ctx context.Context, file string, err error) {
	s.Logger.Warn("webdav backup upload failed", "file", file, "err", err)
	s.Store.NotifyRoles(ctx, []string{"owner", "admin"}, "backup", "备份上云失败",
		file+" 上传到 WebDAV 失败："+err.Error(), "/admin/ops?tab=backup")
}

func webdavAtoi(s string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return n
	}
	return def
}

// apiWebdavTest verifies the configured WebDAV target without uploading data.
func (s *Server) apiWebdavTest(w http.ResponseWriter, r *http.Request) {
	c := s.webdavClient(r.Context())
	if c == nil {
		writeError(w, http.StatusBadRequest, "not_configured", "未配置 WebDAV 地址")
		return
	}
	if err := webdav.QuickURL(c.BaseURL); err != nil {
		writeError(w, http.StatusBadRequest, "bad_url", "WebDAV 地址格式不正确")
		return
	}
	dir := s.webdavDir(r.Context())
	if err := c.EnsureDir(r.Context(), dir); err != nil {
		writeError(w, http.StatusBadGateway, "webdav_failed", err.Error())
		return
	}
	if err := c.Ping(r.Context(), dir); err != nil {
		writeError(w, http.StatusBadGateway, "webdav_failed", err.Error())
		return
	}
	files, err := c.List(r.Context(), dir)
	if err != nil {
		writeError(w, http.StatusBadGateway, "webdav_failed", "目录可访问但无法列出："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dir": dir, "files": len(files)})
}
