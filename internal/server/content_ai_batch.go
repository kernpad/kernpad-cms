package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"kernpad/internal/ai"
	"kernpad/internal/auth"
	"kernpad/internal/model"
)

// apiContentAIBatch runs an AI enrichment action over selected content items:
// summary, seo_description, cover, or all three.
func (s *Server) apiContentAIBatch(w http.ResponseWriter, r *http.Request) {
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
	var client ai.Client
	if action != "cover" {
		var ok bool
		client, ok = s.aiClient(r.Context())
		if !ok {
			writeError(w, http.StatusBadRequest, "ai_not_configured", "AI 助手未启用或缺少接口地址/模型")
			return
		}
	}
	res := s.runContentAIBatch(r.Context(), u, req.IDs, action, client, nil)
	done := len(res.Updated)
	updated := res.Updated
	failed := res.Failed
	if updated == nil {
		updated = []string{}
	}
	if failed == nil {
		failed = []map[string]string{}
	}
	s.audit(r, "content.ai_batch."+action, "bulk", strings.Join(req.IDs, ","), "AI 批量 "+action+" "+strconv.Itoa(done)+" 条")
	writeJSON(w, http.StatusOK, map[string]any{"affected": done, "updated": updated, "failed": failed})
}

type aiBatchResult struct {
	Updated []string
	Failed  []map[string]string
}

// runContentAIBatch applies an AI action to each selected item. It is shared
// by the synchronous endpoint and the background job worker.
func (s *Server) runContentAIBatch(ctx context.Context, u *model.User, ids []string, action string, client ai.Client, onProgress func(done int, res aiBatchResult)) aiBatchResult {
	res := aiBatchResult{Updated: []string{}, Failed: []map[string]string{}}
	for idx, id := range ids {
		emit := func() {
			if onProgress != nil {
				onProgress(idx+1, res)
			}
		}
		c, err := s.Store.ContentByID(ctx, id)
		if err != nil {
			res.Failed = append(res.Failed, map[string]string{"id": id, "error": "not_found"})
			emit()
			continue
		}
		if !s.canEditAs(u, c) {
			res.Failed = append(res.Failed, map[string]string{"id": id, "error": "forbidden"})
			emit()
			continue
		}
		if lock, err := s.Store.ContentLock(ctx, c.ID); err == nil && lock != nil && lock.UserID != u.ID {
			res.Failed = append(res.Failed, map[string]string{"id": id, "error": "locked_by_" + lock.UserName})
			emit()
			continue
		}
		needText := action != "cover"
		if needText && strings.TrimSpace(c.ContentRaw) == "" {
			res.Failed = append(res.Failed, map[string]string{"id": id, "error": "empty_content"})
			emit()
			continue
		}
		if action != "cover" && client.BaseURL == "" && client.Model != ai.LocalModel {
			res.Failed = append(res.Failed, map[string]string{"id": id, "error": "ai_not_configured"})
			emit()
			continue
		}
		orig := *c
		if action == "summary" || action == "all" {
			text, ok := s.aiGenerate(ctx, client, ai.ActionSummary, c.Title, c.ContentRaw, 240, u.ID)
			if !ok {
				res.Failed = append(res.Failed, map[string]string{"id": id, "error": "ai_failed"})
				emit()
				continue
			}
			c.Excerpt = text
		}
		if action == "seo_description" || action == "all" {
			text, ok := s.aiGenerate(ctx, client, ai.ActionSEODesc, c.Title, c.ContentRaw, 320, u.ID)
			if !ok {
				c = &orig
				res.Failed = append(res.Failed, map[string]string{"id": id, "error": "ai_failed"})
				emit()
				continue
			}
			c.SEODescription = text
		}
		if action == "cover" || action == "all" {
			m, err := s.createCoverMedia(ctx, c, u.ID)
			if err != nil {
				c = &orig
				res.Failed = append(res.Failed, map[string]string{"id": id, "error": "cover_failed"})
				emit()
				continue
			}
			c.CoverMediaID = m.ID
			c.CoverURL = m.URL
		}
		summary := "AI 批量"
		switch action {
		case "summary":
			summary = "AI 批量生成摘要"
		case "seo_description":
			summary = "AI 批量生成 SEO 描述"
		case "cover":
			summary = "AI 批量配图"
		case "all":
			summary = "AI 批量摘要/SEO/配图"
		}
		if err := s.Store.UpdateContent(ctx, c, c.Version, summary); err != nil {
			res.Failed = append(res.Failed, map[string]string{"id": id, "error": err.Error()})
			emit()
			continue
		}
		if saved, err := s.Store.ContentByID(ctx, c.ID); err == nil {
			c = saved
		}
		s.meiliSyncAsync(c)
		res.Updated = append(res.Updated, id)
		emit()
	}
	return res
}

func (s *Server) canEditAs(u *model.User, c *model.Content) bool {
	if u == nil {
		return false
	}
	if auth.Can(u.Role, auth.PermContentUpdateAny) {
		return true
	}
	return auth.Can(u.Role, auth.PermContentUpdateOwn) && auth.CanEditContent(u, c.AuthorID)
}

func (s *Server) aiGenerate(ctx context.Context, client ai.Client, action ai.Action, title, content string, maxRunes int, userID string) (string, bool) {
	if len([]rune(content)) > aiMaxContent {
		content = string([]rune(content)[:aiMaxContent])
	}
	if len([]rune(title)) > aiMaxTitle {
		title = string([]rune(title)[:aiMaxTitle])
	}
	client.Extra = s.aiRelatedContext(ctx, title, content)
	out, err := client.ChatTask(ctx, action, title, content)
	if err != nil || strings.TrimSpace(out) == "" {
		return "", false
	}
	out = strings.Trim(strings.TrimSpace(out), "\"'“”")
	if r := []rune(out); len(r) > maxRunes {
		out = string(r[:maxRunes])
	}
	model := client.Model
	if model == "" {
		model = ai.LocalModel
	}
	s.recordAIUsage(ctx, userID, string(action), model, title+"\n"+content, out, "batch")
	return out, true
}

// contentLockConflict reports whether another user currently holds the edit
// lock for contentID. Callers turn this into a 409 responses where needed.
func (s *Server) contentLockConflict(ctx context.Context, r *http.Request, contentID string) (*model.ContentLock, bool) {
	u := userFrom(r)
	if u == nil {
		return nil, false
	}
	lock, err := s.Store.ContentLock(ctx, contentID)
	if err == nil && lock != nil && lock.UserID != u.ID {
		return lock, true
	}
	return nil, false
}

func writeLockConflict(w http.ResponseWriter, lock *model.ContentLock) {
	writeJSON(w, http.StatusConflict, map[string]any{
		"error": map[string]any{"code": "locked_by_other", "message": "内容正由 " + lock.UserName + " 编辑中，请稍后再试"},
		"lock":  lock,
	})
}
