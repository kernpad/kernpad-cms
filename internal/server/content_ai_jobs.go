package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/ai"
	"kernpad/internal/auth"
	"kernpad/internal/model"
)

const aiBatchJobKind = "content.ai_batch"

type contentAIJobProgress struct {
	Total     int                 `json:"total"`
	Done      int                 `json:"done"`
	Failed    int                 `json:"failed"`
	Updated   []string            `json:"updated,omitempty"`
	Errors    []map[string]string `json:"errors,omitempty"`
	UpdatedAt string              `json:"updated_at,omitempty"`
	Running   bool                `json:"running,omitempty"`
}

type aiBatchJobPayload struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"`
	UserID string   `json:"user_id"`
}

func (s *Server) aiJobInit(id string, total int) {
	s.aiJobsMu.Lock()
	defer s.aiJobsMu.Unlock()
	if s.aiJobs == nil {
		s.aiJobs = map[string]*contentAIJobProgress{}
	}
	s.aiJobs[id] = &contentAIJobProgress{Total: total, UpdatedAt: time.Now().Format(time.RFC3339)}
}

func (s *Server) aiJobUpdate(id string, done int, res aiBatchResult) {
	s.aiJobsMu.Lock()
	defer s.aiJobsMu.Unlock()
	if s.aiJobs == nil {
		s.aiJobs = map[string]*contentAIJobProgress{}
	}
	p := s.aiJobs[id]
	if p == nil {
		p = &contentAIJobProgress{}
		s.aiJobs[id] = p
	}
	p.Done = done
	p.Failed = len(res.Failed)
	p.Updated = res.Updated
	p.Errors = res.Failed
	p.Running = true
	p.UpdatedAt = time.Now().Format(time.RFC3339)
}

func (s *Server) aiJobFinish(id string, res aiBatchResult, runErr error) {
	s.aiJobsMu.Lock()
	defer s.aiJobsMu.Unlock()
	if s.aiJobs == nil {
		s.aiJobs = map[string]*contentAIJobProgress{}
	}
	p := s.aiJobs[id]
	if p == nil {
		p = &contentAIJobProgress{}
		s.aiJobs[id] = p
	}
	p.Done = p.Total
	p.Failed = len(res.Failed)
	p.Updated = res.Updated
	p.Errors = res.Failed
	p.Running = false
	p.UpdatedAt = time.Now().Format(time.RFC3339)
	if runErr != nil {
		p.Errors = append([]map[string]string{{"error": runErr.Error()}}, res.Failed...)
	}
}

func (s *Server) aiJobSnapshot(id string) *contentAIJobProgress {
	s.aiJobsMu.Lock()
	defer s.aiJobsMu.Unlock()
	p := s.aiJobs[id]
	if p == nil {
		return nil
	}
	cp := *p
	cp.Updated = append([]string(nil), p.Updated...)
	cp.Errors = append([]map[string]string(nil), p.Errors...)
	return &cp
}

func (s *Server) aiBatchBudget(ctx context.Context) (limit, used int) {
	limit = atoiDefault(s.Store.Settings(ctx)["ai.budget_items"], 0)
	if limit <= 0 {
		return 0, 0
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	jobs, err := s.Store.ListJobs(ctx, 200)
	if err != nil {
		return limit, 0
	}
	for _, j := range jobs {
		if j.Kind != aiBatchJobKind || j.CreatedAt.Before(monthStart) {
			continue
		}
		if j.LastError == "已取消" {
			continue
		}
		var p aiBatchJobPayload
		if json.Unmarshal([]byte(j.Payload), &p) == nil {
			used += len(p.IDs)
		}
	}
	return limit, used
}

// apiContentAIJobCreate queues an asynchronous AI batch job.
func (s *Server) apiContentAIJobCreate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有使用 AI 助手的权限")
		return
	}
	var req struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 50 {
		writeError(w, http.StatusBadRequest, "bad_ids", "一次最多处理 50 条内容")
		return
	}
	action := strings.TrimSpace(req.Action)
	switch action {
	case "summary", "seo_description", "cover", "all":
	default:
		writeError(w, http.StatusBadRequest, "bad_action", "不支持的批量 AI 动作")
		return
	}
	if action != "cover" {
		if _, ok := s.aiClient(r.Context()); !ok {
			writeError(w, http.StatusBadRequest, "ai_not_configured", "AI 助手已关闭")
			return
		}
	}
	limit, used := s.aiBatchBudget(r.Context())
	if limit > 0 && used+len(req.IDs) > limit {
		writeError(w, http.StatusTooManyRequests, "ai_budget_exceeded", fmt.Sprintf("本月 AI 批量额度为 %d 条，已用 %d 条，本次需要 %d 条", limit, used, len(req.IDs)))
		return
	}
	job, err := s.Store.CreateJob(r.Context(), aiBatchJobKind, aiBatchJobPayload{IDs: req.IDs, Action: action, UserID: u.ID}, time.Now())
	if err != nil {
		storeErr(w, err)
		return
	}
	s.aiJobInit(job.ID, len(req.IDs))
	s.audit(r, "content.ai_job.create", "job", job.ID, "创建 AI 批量任务 "+action+" "+fmt.Sprint(len(req.IDs))+" 条")
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job, "budget": map[string]int{"limit": limit, "used": used + len(req.IDs)}})
}

// apiContentAIJobsList returns recent AI batch jobs with live progress.
func (s *Server) apiContentAIJobsList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有查看 AI 任务的权限")
		return
	}
	jobs, err := s.Store.ListJobs(r.Context(), 200)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0)
	for _, j := range jobs {
		if j.Kind != aiBatchJobKind {
			continue
		}
		var p aiBatchJobPayload
		_ = json.Unmarshal([]byte(j.Payload), &p)
		progress := s.aiJobSnapshot(j.ID)
		if progress == nil {
			progress = &contentAIJobProgress{Total: len(p.IDs)}
			if j.Status == "done" || j.Status == "failed" {
				progress.Done = progress.Total
			}
		}
		progress.Running = j.Status == "running"
		out = append(out, map[string]any{
			"id": j.ID, "status": j.Status, "error": j.LastError, "attempts": j.Attempts,
			"created_at": j.CreatedAt, "updated_at": j.UpdatedAt, "run_at": j.RunAt,
			"action": p.Action, "progress": progress,
		})
	}
	limit, used := s.aiBatchBudget(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  out,
		"budget": map[string]int{"limit": limit, "used": used},
	})
}

func (s *Server) loadAIJob(w http.ResponseWriter, r *http.Request) *model.Job {
	j, err := s.Store.JobByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return nil
	}
	if j.Kind != aiBatchJobKind {
		writeError(w, http.StatusNotFound, "not_found", "任务不存在")
		return nil
	}
	return j
}

func (s *Server) apiContentAIJobCancel(w http.ResponseWriter, r *http.Request) {
	j := s.loadAIJob(w, r)
	if j == nil {
		return
	}
	if j.Status != "pending" {
		writeError(w, http.StatusConflict, "not_pending", "只有排队中的任务可以取消，运行中的任务请等待完成")
		return
	}
	if err := s.Store.CancelJob(r.Context(), j.ID); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "content.ai_job.cancel", "job", j.ID, "取消 AI 批量任务")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiContentAIJobRetry(w http.ResponseWriter, r *http.Request) {
	j := s.loadAIJob(w, r)
	if j == nil {
		return
	}
	if j.Status == "running" {
		writeError(w, http.StatusConflict, "running", "任务正在运行")
		return
	}
	var p aiBatchJobPayload
	_ = json.Unmarshal([]byte(j.Payload), &p)
	// A cancelled job does not consume budget; retrying it counts again and
	// must respect the monthly quota just like a new job.
	if j.LastError == "已取消" && len(p.IDs) > 0 {
		limit, used := s.aiBatchBudget(r.Context())
		if limit > 0 && used+len(p.IDs) > limit {
			writeError(w, http.StatusTooManyRequests, "ai_budget_exceeded", fmt.Sprintf("本月 AI 批量额度为 %d 条，已用 %d 条，重试需要 %d 条", limit, used, len(p.IDs)))
			return
		}
	}
	if err := s.Store.RetryJob(r.Context(), j.ID); err != nil {
		storeErr(w, err)
		return
	}
	s.aiJobInit(j.ID, len(p.IDs))
	s.audit(r, "content.ai_job.retry", "job", j.ID, "重试 AI 批量任务")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// executeContentAIJob is the background worker implementation.
func (s *Server) executeContentAIJob(ctx context.Context, j model.Job) error {
	var payload aiBatchJobPayload
	if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil {
		return fmt.Errorf("payload 解析失败：%w", err)
	}
	if len(payload.IDs) == 0 || len(payload.IDs) > 50 {
		return errors.New("任务内容数量无效")
	}
	u, err := s.Store.UserByID(ctx, payload.UserID)
	if err != nil {
		return fmt.Errorf("任务发起人不存在：%w", err)
	}
	if !auth.Can(u.Role, auth.PermContentCreate) {
		return errors.New("任务发起人已无 AI 使用权限")
	}
	var client ai.Client
	if payload.Action != "cover" {
		var ok bool
		client, ok = s.aiClient(ctx)
		if !ok {
			return errors.New("AI 助手已关闭")
		}
	}
	res := s.runContentAIBatch(ctx, u, payload.IDs, payload.Action, client, func(done int, cur aiBatchResult) {
		s.aiJobUpdate(j.ID, done, cur)
	})
	done := len(res.Updated)
	summary := fmt.Sprintf("AI 批量 %s：成功 %d / %d 条，失败 %d 条", payload.Action, done, len(payload.IDs), len(res.Failed))
	_ = s.Store.Audit(ctx, &model.Audit{UserID: u.ID, Username: u.Name(), Action: "content.ai_batch." + payload.Action, ObjectType: "job", ObjectID: j.ID, Detail: summary})
	notifyTitle := "AI 批量任务完成"
	if len(res.Updated) == 0 && len(res.Failed) > 0 {
		notifyTitle = "AI 批量任务失败"
	}
	_ = s.Store.AddNotification(ctx, u.ID, "content.ai_job", notifyTitle, summary, "/content?ai_jobs=1")
	var runErr error
	if len(res.Updated) == 0 && len(res.Failed) > 0 {
		first := "unknown"
		if len(res.Failed) > 0 {
			first = res.Failed[0]["error"]
		}
		runErr = errors.New("AI 批量全部失败：" + first)
	}
	s.aiJobFinish(j.ID, res, runErr)
	return runErr
}
