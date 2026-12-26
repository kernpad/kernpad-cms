package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"kernpad/internal/storage"
)

// uploadChunks uploads missing chunks with bounded concurrency. The chunk list
// is fixed before uploads start so the manifest is deterministic.
func (s *Server) uploadChunks(ctx context.Context, cfg storage.Config, prefix string, data []byte, chunks []string, have map[string]bool) (uploaded int, err error) {
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for i, cs := range chunks {
		if have[cs+".bin"] {
			continue
		}
		off := i * incChunkSize
		end := off + incChunkSize
		if end > len(data) {
			end = len(data)
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(key string, payload []byte) {
			defer wg.Done()
			defer func() { <-sem }()
			if e := cfg.PutObject(ctx, key, "application/octet-stream", payload); e != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = e
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			uploaded++
			mu.Unlock()
		}(prefix+"/chunks/"+cs+".bin", data[off:end])
	}
	wg.Wait()
	return uploaded, firstErr
}

// gcBackupChunks removes chunk objects that no manifest references.
func (s *Server) gcBackupChunks(ctx context.Context) (removed, kept int, err error) {
	cfg := storage.FromSettings(s.Store.Settings(ctx))
	if !cfg.Ready() {
		return 0, 0, errors.New("对象存储未配置")
	}
	prefix := strings.TrimSpace(s.Store.Settings(ctx)["backup.prefix"])
	if prefix == "" {
		prefix = "backups/kernpad"
	}
	manifests, err := cfg.List(ctx, prefix+"/manifests/")
	if err != nil {
		return 0, 0, err
	}
	referenced := map[string]bool{}
	for _, o := range manifests {
		if !strings.HasSuffix(o.Key, ".json") {
			continue
		}
		raw, _, err := cfg.GetObject(ctx, o.Key)
		if err != nil {
			return 0, 0, err
		}
		var m incManifest
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		for _, cs := range m.Chunks {
			referenced[cs] = true
		}
	}
	chunks, err := cfg.List(ctx, prefix+"/chunks/")
	if err != nil {
		return 0, 0, err
	}
	for _, o := range chunks {
		base := filepath.Base(o.Key)
		hash := strings.TrimSuffix(base, ".bin")
		if referenced[hash] {
			kept++
			continue
		}
		if err := cfg.DeleteObject(ctx, o.Key); err != nil {
			return removed, kept, err
		}
		removed++
	}
	return removed, kept, nil
}

// runScheduledDrill validates the newest local backup without restoring it.
func (s *Server) runScheduledDrill(ctx context.Context) error {
	start := time.Now()
	dir := s.backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var newest string
	var newestTime time.Time
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !isBackupFileName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if newest == "" || info.ModTime().After(newestTime) {
			newest = name
			newestTime = info.ModTime()
		}
	}
	now := time.Now().Format(time.RFC3339)
	if newest == "" {
		_ = s.Store.SetSettings(ctx, map[string]string{
			"ops.drill_last":        now,
			"ops.drill_last_status": "no_backup",
			"ops.drill_result":      "本地没有可演练的备份",
		})
		s.recordDrill(ctx, "scheduled", "no_backup", "", "本地没有可演练的备份", "no backup", time.Since(start).Milliseconds())
		if s.Store.Settings(ctx)["ops.drill_alert_fail"] != "0" {
			s.notifyIMAsync("恢复演练失败：本地没有可演练的备份")
		}
		return errors.New("没有可演练的备份")
	}
	report, kind, msg := s.previewBackupFile(ctx, filepath.Join(dir, newest), newest)
	status := "ok"
	summary := "备份可读、结构与当前数据库兼容"
	if msg != "" {
		status = kind
		summary = msg
	} else if report != nil {
		if b, err := json.Marshal(map[string]any{
			"file": newest, "type": report["type"], "tables": report["tables"],
			"total_rows": report["total_rows"], "compatible": report["compatible"],
		}); err == nil {
			summary = string(b)
		}
	}
	_ = s.Store.SetSettings(ctx, map[string]string{
		"ops.drill_last":        now,
		"ops.drill_last_status": status,
		"ops.drill_result":      summary,
	})
	errMsg := ""
	if status != "ok" {
		errMsg = summary
	}
	s.recordDrill(ctx, "scheduled", status, newest, summary, errMsg, time.Since(start).Milliseconds())
	if status != "ok" && s.Store.Settings(ctx)["ops.drill_alert_fail"] != "0" {
		s.notifyIMAsync("恢复演练失败：" + summary)
	}
	if status != "ok" {
		return fmt.Errorf("演练失败: %s", summary)
	}
	return nil
}

// runScheduledDrillCheck enqueues a drill job when the configured interval elapsed.
func (s *Server) runScheduledDrillCheck(ctx context.Context) {
	st := s.Store.Settings(ctx)
	hours, _ := strconv.Atoi(strings.TrimSpace(st["ops.drill_interval_hours"]))
	if hours <= 0 {
		return
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(st["ops.drill_last"]))
	if err == nil && time.Since(last) < time.Duration(hours)*time.Hour {
		return
	}
	if _, err := s.Store.CreateJob(ctx, "backup.drill", map[string]any{}, time.Now()); err != nil {
		s.Logger.Warn("enqueue backup drill", "err", err)
	}
}
