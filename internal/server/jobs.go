package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/model"
	"kernpad/internal/storage"
	"kernpad/internal/store"
)

// jobKinds is the allow-list of background tasks that can be queued from the
// admin UI. Keeping it explicit prevents arbitrary work from being injected.
var jobKinds = map[string]string{
	"backup.create":        "创建一次站点备份",
	"search.reindex":       "重建搜索索引",
	"site.scanlinks":       "扫描站内链接并生成报告",
	"media.derive":         "为直传图片生成 WebP 与缩略图",
	"content.publish":      "立即发布指定内容（payload.id）",
	"plugin.autoupdate":    "执行一次插件自动更新",
	"storage.delete":       "删除对象存储文件（payload.key）",
	"backup.gc":            "清理未引用的备份分片",
	"backup.drill":         "运行一次异地恢复演练",
	"newsletter.broadcast": "按分段群发订阅邮件（定时）",
	"readers.expire":       "清理已过期的读者会员",
	"webmention.send":      "向文章外链站点发送 Webmention（payload.id）",
	"content.ai_batch":     "异步执行内容 AI 批量摘要 / SEO / 配图任务",
}

// runJobs claims and executes due jobs. Called by the scheduler every 15s.
func (s *Server) runJobs(ctx context.Context) {
	jobs, err := s.Store.ClaimJobs(ctx, 5)
	if err != nil {
		s.Logger.Warn("claim jobs failed", "err", err)
		return
	}
	for _, j := range jobs {
		job := j
		err := s.executeJob(ctx, job)
		if err != nil {
			s.Logger.Warn("job failed", "kind", job.Kind, "id", job.ID, "err", err)
		}
		if e := s.Store.FinishJob(ctx, job.ID, err); e != nil {
			s.Logger.Warn("finish job failed", "err", e)
		}
	}
}

func (s *Server) executeJob(ctx context.Context, j model.Job) error {
	switch j.Kind {
	case "backup.create":
		_, _, _, err := s.createBackup(ctx)
		return err
	case "search.reindex":
		n, err := s.Store.RebuildSearchIndex(ctx)
		if err == nil {
			s.Logger.Info("rebuilt search index", "documents", n)
		}
		return err
	case "media.derive":
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil {
			return fmt.Errorf("payload 解析失败：%w", err)
		}
		if strings.TrimSpace(payload.ID) == "" {
			return errors.New("payload 缺少 id")
		}
		return s.deriveMedia(ctx, payload.ID)
	case "media.transcode":
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil {
			return fmt.Errorf("payload 解析失败：%w", err)
		}
		if strings.TrimSpace(payload.ID) == "" {
			return errors.New("payload 缺少 id")
		}
		return s.transcodeMedia(ctx, payload.ID)
	case "site.scanlinks":
		var payload struct {
			Base string `json:"base"`
		}
		if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil {
			return fmt.Errorf("payload 解析失败：%w", err)
		}
		n, err := s.scanLinks(ctx, payload.Base)
		if err == nil {
			s.Logger.Info("link scan finished", "checked", n)
		}
		return err
	case "content.publish":
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil {
			return fmt.Errorf("payload 解析失败：%w", err)
		}
		if strings.TrimSpace(payload.ID) == "" {
			return errors.New("payload 缺少 id")
		}
		return s.Store.SetContentStatus(ctx, payload.ID, "published")
	case "content.ai_batch":
		return s.executeContentAIJob(ctx, j)
	case "plugin.autoupdate":
		if s.Store.Settings(ctx)["plugins.auto_update"] != "1" {
			return errors.New("自动更新未开启，请先在设置中启用")
		}
		sum, err := s.runPluginAutoUpdateLocked(ctx)
		if err != nil {
			return err
		}
		s.Logger.Info("plugin auto-update job finished",
			"checked", sum.Checked, "upgraded", sum.Upgraded,
			"rolled_back", sum.RolledBack, "failed", sum.Failed, "skipped", sum.Skipped)
		return nil
	case "storage.delete":
		var payload struct {
			Key     string `json:"key"`
			Attempt int    `json:"attempt"`
		}
		if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil {
			return fmt.Errorf("payload 解析失败: %w", err)
		}
		cfg := storage.FromSettings(s.Store.Settings(ctx))
		if !cfg.Ready() || strings.TrimSpace(payload.Key) == "" {
			return errors.New("对象存储未配置或 key 为空")
		}
		if err := cfg.DeleteObject(ctx, payload.Key); err != nil {
			maxRetries := 20
			if v, perr := strconv.Atoi(strings.TrimSpace(s.Store.Settings(ctx)["storage.delete_max_retries"])); perr == nil && v >= 1 && v <= 100 {
				maxRetries = v
			}
			if payload.Attempt < maxRetries {
				_, _ = s.Store.CreateJob(ctx, "storage.delete",
					map[string]any{"key": payload.Key, "attempt": payload.Attempt + 1},
					time.Now().Add(backoffRetryDelay(payload.Attempt+1)))
			} else {
				_, _ = s.Store.EnqueueCompensation(ctx, "storage.delete", payload.Key)
			}
			return err
		}
		return nil
	case "backup.gc":
		_, _, err := s.gcBackupChunks(ctx)
		return err
	case "backup.drill":
		return s.runScheduledDrill(ctx)
	case "newsletter.broadcast":
		return s.executeNewsletterJob(ctx, j)
	case "readers.expire":
		_, err := s.Store.ExpireReaders(ctx)
		return err
	case "webmention.send":
		return s.executeWebmentionSend(ctx, j.Payload)
	default:
		return fmt.Errorf("未知任务类型 %q", j.Kind)
	}
}

// backoffRetryDelay grows exponentially from one minute and caps at six hours
// so a flaky object store does not hammer the API or wait days for a retry.
func backoffRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := time.Minute << uint(attempt-1)
	if d > 6*time.Hour || d < 0 {
		return 6 * time.Hour
	}
	return d
}

func (s *Server) apiJobCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
		RunAt   string          `json:"run_at"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if _, ok := jobKinds[kind]; !ok {
		writeError(w, http.StatusBadRequest, "bad_kind", "不支持的任务类型")
		return
	}
	runAt := time.Now()
	if req.RunAt != "" {
		t, err := time.Parse(time.RFC3339, req.RunAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_time", "run_at 需为 RFC3339 时间")
			return
		}
		runAt = t
	}
	var payload any
	if len(req.Payload) > 0 {
		if err := json.Unmarshal(req.Payload, &payload); err != nil {
			writeError(w, http.StatusBadRequest, "bad_payload", "payload 必须是 JSON")
			return
		}
	}
	job, err := s.Store.CreateJob(r.Context(), kind, payload, runAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create_failed", err.Error())
		return
	}
	s.audit(r, "job.create", "job", job.ID, "创建任务 "+kind)
	writeJSON(w, http.StatusCreated, map[string]any{"job": job})
}

func (s *Server) apiJobRun(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.RunJobNow(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrJobNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "任务不存在或正在运行")
			return
		}
		writeError(w, http.StatusInternalServerError, "run_failed", err.Error())
		return
	}
	s.audit(r, "job.run", "job", id, "手动触发任务")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiJobDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.DeleteJob(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrJobNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "任务不存在或正在运行")
			return
		}
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	s.audit(r, "job.delete", "job", id, "删除任务")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
