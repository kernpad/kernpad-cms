package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/ai"
	"kernpad/internal/auth"
)

type aiPrompt struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Scene        string `json:"scene"`
	SystemPrompt string `json:"system_prompt"`
	UserPrompt   string `json:"user_prompt"`
	Builtin      bool   `json:"builtin"`
	UpdatedAt    string `json:"updated_at"`
}

// builtinAIPrompts is derived from ai.BuiltinPrompts so the template library
// and the direct assistant path share one set of output prompts.
var builtinAIPrompts = func() []aiPrompt {
	out := make([]aiPrompt, 0, len(ai.BuiltinPrompts))
	for _, p := range ai.BuiltinPrompts {
		out = append(out, aiPrompt{
			ID: p.ID, Name: p.Name, Scene: string(p.Scene),
			SystemPrompt: p.SystemPrompt, UserPrompt: p.UserPrompt, Builtin: true,
		})
	}
	return out
}()

func randomHexID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return prefix + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return prefix + hex.EncodeToString(b)
}

// ensureAIPrompts seeds missing built-in prompt templates and refreshes stale
// built-in definitions after an upgrade, so improved output prompts reach
// existing installations too. Custom templates are never touched.
func (s *Server) ensureAIPrompts(ctx context.Context) {
	if s.DB == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, p := range builtinAIPrompts {
		var name, scene, sys, usr string
		err := s.DB.QueryRowContext(ctx, `SELECT name,scene,system_prompt,user_prompt FROM kp_ai_prompts WHERE id=?`, p.ID).
			Scan(&name, &scene, &sys, &usr)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, _ = s.DB.ExecContext(ctx, `INSERT INTO kp_ai_prompts (id,name,scene,system_prompt,user_prompt,builtin,updated_at) VALUES (?,?,?,?,?,?,?)`,
				p.ID, p.Name, p.Scene, p.SystemPrompt, p.UserPrompt, boolInt(p.Builtin), now)
		case err == nil && (name != p.Name || scene != p.Scene || sys != p.SystemPrompt || usr != p.UserPrompt):
			_, _ = s.DB.ExecContext(ctx, `UPDATE kp_ai_prompts SET name=?, scene=?, system_prompt=?, user_prompt=?, builtin=?, updated_at=? WHERE id=?`,
				p.Name, p.Scene, p.SystemPrompt, p.UserPrompt, boolInt(p.Builtin), now, p.ID)
		}
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Server) apiAIPromptList(w http.ResponseWriter, r *http.Request) {
	if u := userFrom(r); u == nil || !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有使用 AI 助手的权限")
		return
	}
	s.ensureAIPrompts(r.Context())
	rows, err := s.DB.QueryContext(r.Context(), `SELECT id,name,scene,system_prompt,user_prompt,builtin,updated_at FROM kp_ai_prompts ORDER BY builtin DESC, name`)
	if err != nil {
		storeErr(w, err)
		return
	}
	defer rows.Close()
	out := []aiPrompt{}
	for rows.Next() {
		var p aiPrompt
		var builtin int
		if err := rows.Scan(&p.ID, &p.Name, &p.Scene, &p.SystemPrompt, &p.UserPrompt, &builtin, &p.UpdatedAt); err != nil {
			storeErr(w, err)
			return
		}
		p.Builtin = builtin != 0
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) apiAIPromptSave(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermSettingsWrite) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	var req aiPrompt
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Scene = strings.TrimSpace(req.Scene)
	if req.Name == "" || len([]rune(req.Name)) > 80 {
		writeError(w, http.StatusBadRequest, "bad_name", "提示词名称必填且不超过 80 字")
		return
	}
	if len([]rune(req.SystemPrompt)) > 8000 || len([]rune(req.UserPrompt)) > 8000 {
		writeError(w, http.StatusBadRequest, "too_large", "提示词内容不能超过 8000 字")
		return
	}
	if strings.TrimSpace(req.SystemPrompt) == "" || strings.TrimSpace(req.UserPrompt) == "" {
		writeError(w, http.StatusBadRequest, "empty_prompt", "系统提示词与用户提示词均不能为空")
		return
	}
	creating := req.ID == ""
	if creating {
		req.ID = randomHexID("aip_")
	} else {
		var builtin int
		err := s.DB.QueryRowContext(r.Context(), `SELECT builtin FROM kp_ai_prompts WHERE id=?`, req.ID).Scan(&builtin)
		if err == nil && builtin != 0 {
			writeError(w, http.StatusBadRequest, "builtin_prompt", "内置提示词不可修改，请新建自定义提示词")
			return
		}
		if err != nil {
			creating = true
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var err error
	if creating {
		_, err = s.DB.ExecContext(r.Context(), `INSERT INTO kp_ai_prompts (id,name,scene,system_prompt,user_prompt,builtin,updated_at) VALUES (?,?,?,?,?,0,?)`,
			req.ID, req.Name, req.Scene, req.SystemPrompt, req.UserPrompt, now)
	} else {
		_, err = s.DB.ExecContext(r.Context(), `UPDATE kp_ai_prompts SET name=?, scene=?, system_prompt=?, user_prompt=?, updated_at=? WHERE id=?`,
			req.Name, req.Scene, req.SystemPrompt, req.UserPrompt, now, req.ID)
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "ai.prompt.save", "ai_prompt", req.ID, "保存 AI 提示词："+req.Name)
	req.Builtin = false
	req.UpdatedAt = now
	writeJSON(w, http.StatusOK, map[string]any{"item": req})
}

func (s *Server) apiAIPromptDelete(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermSettingsWrite) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	id := chi.URLParam(r, "id")
	var builtin int
	if err := s.DB.QueryRowContext(r.Context(), `SELECT builtin FROM kp_ai_prompts WHERE id=?`, id).Scan(&builtin); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "提示词不存在")
		return
	}
	if builtin != 0 {
		writeError(w, http.StatusBadRequest, "builtin_prompt", "内置提示词不可删除")
		return
	}
	if _, err := s.DB.ExecContext(r.Context(), `DELETE FROM kp_ai_prompts WHERE id=?`, id); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "ai.prompt.delete", "ai_prompt", id, "删除 AI 提示词")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) aiLoadPrompt(ctx context.Context, id string) (*aiPrompt, error) {
	s.ensureAIPrompts(ctx)
	var p aiPrompt
	var builtin int
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,scene,system_prompt,user_prompt,builtin,updated_at FROM kp_ai_prompts WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.Scene, &p.SystemPrompt, &p.UserPrompt, &builtin, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	p.Builtin = builtin != 0
	return &p, nil
}

func (s *Server) aiRenderPrompt(p *aiPrompt, action, title, content string) (string, string) {
	rep := strings.NewReplacer("{{title}}", title, "{{content}}", content, "{{action}}", action)
	return rep.Replace(p.SystemPrompt), rep.Replace(p.UserPrompt)
}

// recordAIUsage stores a lightweight, inspectable record of assistant calls.
// Token counts are estimated from rune counts when the provider does not
// return usage metadata.
func (s *Server) recordAIUsage(ctx context.Context, userID, action, model, prompt, completion, source string) {
	if s.DB == nil {
		return
	}
	pt := len([]rune(prompt))/2 + 1
	ct := len([]rune(completion))/2 + 1
	st := s.Store.Settings(ctx)
	pin := floatDefault(st["ai.price_in_per_1k"], 0)
	pout := floatDefault(st["ai.price_out_per_1k"], 0)
	if pin < 0 {
		pin = 0
	}
	if pout < 0 {
		pout = 0
	}
	cost := int64((float64(pt)*pin + float64(ct)*pout) * 1000)
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO kp_ai_usage (id,created_at,user_id,action,model,prompt_tokens,completion_tokens,cost_micros,source) VALUES (?,?,?,?,?,?,?,?,?)`,
		randomHexID("aiu_"), time.Now().UTC().Format(time.RFC3339Nano), userID, action, model, pt, ct, cost, source)
	// Keep the table bounded.
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM kp_ai_usage WHERE created_at < ?`,
		time.Now().UTC().AddDate(0, 0, -90).Format(time.RFC3339))
}

func (s *Server) apiAIStatus(w http.ResponseWriter, r *http.Request) {
	if u := userFrom(r); u == nil || !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有使用 AI 助手的权限")
		return
	}
	if s.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "db_unavailable", "数据库暂不可用")
		return
	}
	s.ensureAIPrompts(r.Context())
	st := s.Store.Settings(r.Context())
	client, ok := s.aiClient(r.Context())
	monthStart := time.Now().UTC().Format("2006-01") + "-01T00:00:00Z"
	var calls, pt, ct int
	var cost int64
	_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(cost_micros),0) FROM kp_ai_usage WHERE created_at >= ?`, monthStart).
		Scan(&calls, &pt, &ct, &cost)
	var prompts int
	_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM kp_ai_prompts`).Scan(&prompts)
	budgetCost := floatDefault(st["ai.budget_cost"], 0)
	costYuan := float64(cost) / 1e6
	overBudget := budgetCost > 0 && costYuan >= budgetCost
	local := !ok || client.BaseURL == ""
	model := client.Model
	if model == "" {
		model = ai.LocalModel
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": ok, "local": local, "model": model, "base_url": client.BaseURL,
		"prompt_count": prompts, "month_calls": calls, "prompt_tokens": pt,
		"completion_tokens": ct, "cost_yuan": costYuan, "budget_cost": budgetCost,
		"over_budget": overBudget, "rate_limit_per_hour": 20,
	})
}

func (s *Server) apiAITest(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有使用 AI 助手的权限")
		return
	}
	client, ok := s.aiClient(r.Context())
	if !ok {
		writeError(w, http.StatusBadRequest, "ai_not_configured", "AI 助手已关闭")
		return
	}
	start := time.Now()
	var sample string
	var err error
	if client.Model == ai.LocalModel || client.BaseURL == "" {
		sample, err = ai.LocalAssist(ai.ActionSummary, "连接测试", "Kernpad AI 助手连接测试：本地规则引擎可以直接使用，不需要网络和密钥。")
	} else {
		sample, err = client.Chat(r.Context(), "你是连接测试助手。", "请只回复：连接正常")
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "ai_failed", err.Error())
		return
	}
	model := client.Model
	if model == "" {
		model = ai.LocalModel
	}
	s.recordAIUsage(r.Context(), u.ID, "test", model, "连接测试", sample, "test")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "local": client.BaseURL == "", "model": model,
		"latency_ms": time.Since(start).Milliseconds(), "sample": sample,
	})
}

func (s *Server) apiAIUsage(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermStatsRead) {
		writeError(w, http.StatusForbidden, "forbidden", "Permission denied")
		return
	}
	days := 30
	if n, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && n > 0 && n <= 90 {
		days = n
	}
	since := time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339)
	rows, err := s.DB.QueryContext(r.Context(), `SELECT substr(created_at,1,10) AS day, action, model, COUNT(*), COALESCE(SUM(prompt_tokens+completion_tokens),0), COALESCE(SUM(cost_micros),0)
		FROM kp_ai_usage WHERE created_at >= ? GROUP BY substr(created_at,1,10), action, model ORDER BY day DESC, action`, since)
	if err != nil {
		storeErr(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		Day      string  `json:"day"`
		Action   string  `json:"action"`
		Model    string  `json:"model"`
		Calls    int     `json:"calls"`
		Tokens   int     `json:"tokens"`
		CostYuan float64 `json:"cost_yuan"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		var micros int64
		if err := rows.Scan(&x.Day, &x.Action, &x.Model, &x.Calls, &x.Tokens, &micros); err != nil {
			storeErr(w, err)
			return
		}
		x.CostYuan = float64(micros) / 1e6
		out = append(out, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "days": days})
}
