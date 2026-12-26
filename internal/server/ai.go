package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"kernpad/internal/ai"
	"kernpad/internal/auth"
)

const (
	aiMaxContent = 20000
	aiMaxTitle   = 200
)

type aiRateLimiter struct {
	mu    sync.Mutex
	hits  map[string][]time.Time
	limit int
	win   time.Duration
}

func newAIRateLimiter(limit int, win time.Duration) *aiRateLimiter {
	return &aiRateLimiter{hits: map[string][]time.Time{}, limit: limit, win: win}
}

func (l *aiRateLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := now.Add(-l.win)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func (s *Server) aiClient(ctx context.Context) (ai.Client, bool) {
	st := s.Store.Settings(ctx)
	// Empty means default-on (built-in engine available out of the box);
	// only an explicit "0" turns the assistant off.
	if st["ai.enabled"] == "0" {
		return ai.Client{}, false
	}
	base := strings.TrimSpace(st["ai.base_url"])
	model := strings.TrimSpace(st["ai.model"])
	if base == "" || model == "" {
		// No external endpoint: fall back to the built-in deterministic engine.
		if st["ai.local_fallback"] == "0" {
			return ai.Client{}, false
		}
		return ai.Client{Model: ai.LocalModel}, true
	}
	maxTokens := 800
	if v := atoiDefault(st["ai.max_tokens"], 800); v > 0 && v <= 4000 {
		maxTokens = v
	}
	temp := 0.7
	if v := floatDefault(st["ai.temperature"], 0.7); v >= 0 && v <= 2 {
		temp = v
	}
	return ai.Client{
		BaseURL:     base,
		APIKey:      strings.TrimSpace(st["ai.api_key"]),
		Model:       model,
		Timeout:     60 * time.Second,
		MaxTokens:   maxTokens,
		Temperature: temp,
	}, true
}

// apiAIAssist runs one writing-assistant action.
func (s *Server) apiAIAssist(w http.ResponseWriter, r *http.Request) {
	if u := userFrom(r); u == nil || !auth.Can(u.Role, auth.PermContentCreate) {
		writeError(w, http.StatusForbidden, "forbidden", "没有使用 AI 助手的权限")
		return
	}
	if s.aiLimiter != nil && !s.aiLimiter.allow("u:"+sessionUserID(r)) {
		writeError(w, http.StatusTooManyRequests, "ai_rate_limited", "AI 调用过于频繁，请稍后再试")
		return
	}
	var req struct {
		Action   string `json:"action"`
		Title    string `json:"title"`
		Content  string `json:"content"`
		PromptID string `json:"prompt_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	action := ai.Action(strings.TrimSpace(req.Action))
	switch action {
	case ai.ActionSummary, ai.ActionTitles, ai.ActionContinue, ai.ActionPolish, ai.ActionSEODesc:
	default:
		writeError(w, http.StatusBadRequest, "invalid_action", "不支持的 AI 动作")
		return
	}
	title := strings.TrimSpace(req.Title)
	content := strings.TrimSpace(req.Content)
	if len([]rune(content)) > aiMaxContent || len([]rune(title)) > aiMaxTitle {
		writeError(w, http.StatusBadRequest, "too_large", "内容过长，请分段处理")
		return
	}
	if content == "" {
		writeError(w, http.StatusBadRequest, "empty_content", "正文为空")
		return
	}
	client, ok := s.aiClient(r.Context())
	if !ok {
		writeError(w, http.StatusBadRequest, "ai_not_configured", "AI 助手已关闭")
		return
	}
	client.Extra = s.aiRelatedContext(r.Context(), title, content)
	var out string
	var err error
	promptID := strings.TrimSpace(req.PromptID)
	if promptID != "" {
		p, perr := s.aiLoadPrompt(r.Context(), promptID)
		if perr != nil {
			writeError(w, http.StatusBadRequest, "invalid_prompt", "提示词模板不存在")
			return
		}
		sys, usr := s.aiRenderPrompt(p, string(action), title, content)
		if client.Model == ai.LocalModel || client.BaseURL == "" {
			out, err = client.ChatTask(r.Context(), action, title, content)
		} else {
			out, err = client.Chat(r.Context(), sys, usr)
		}
	} else {
		out, err = client.ChatTask(r.Context(), action, title, content)
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "ai_failed", err.Error())
		return
	}
	model := client.Model
	if model == "" {
		model = ai.LocalModel
	}
	s.recordAIUsage(r.Context(), sessionUserID(r), string(action), model, title+"\n"+content, out, "assist")
	writeJSON(w, http.StatusOK, map[string]any{"action": string(action), "text": out})
}

// sessionUserID returns the authenticated user id, or "anon".
func sessionUserID(r *http.Request) string {
	if u := userFrom(r); u != nil {
		return u.ID
	}
	return "anon"
}

func atoiDefault(s string, def int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func floatDefault(s string, def float64) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	var v float64
	var frac, scale float64 = 0, 1
	seen := false
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			if seen {
				frac = frac*10 + float64(c-'0')
				scale *= 10
			} else {
				v = v*10 + float64(c-'0')
			}
		case c == '.' && !seen:
			seen = true
		default:
			return def
		}
	}
	if seen {
		v += frac / scale
	}
	return v
}
