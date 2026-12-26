// Package ai provides a small OpenAI-compatible chat client used by the
// writing assistant. It deliberately keeps no state: callers pass settings.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to an OpenAI-compatible /chat/completions endpoint.
type Client struct {
	BaseURL     string
	APIKey      string
	Model       string
	Timeout     time.Duration
	MaxTokens   int
	Temperature float64
	// Extra is optional system context (brand voice, bans...) appended by
	// ChatTask for external models. LocalModel ignores it.
	Extra string
}

// Chat sends one system+user exchange and returns the assistant text.
func (c Client) Chat(ctx context.Context, system, user string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		return "", fmt.Errorf("未配置 AI 接口地址")
	}
	if !strings.HasSuffix(base, "/chat/completions") {
		base += "/chat/completions"
	}
	body := map[string]any{
		"model": c.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"stream": false,
	}
	if c.MaxTokens > 0 {
		body["max_tokens"] = c.MaxTokens
	}
	if c.Temperature > 0 {
		body["temperature"] = c.Temperature
	}
	raw, _ := json.Marshal(body)
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return "", fmt.Errorf("AI 请求失败：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("AI 接口返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("AI 响应不是合法 JSON：%w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return "", fmt.Errorf("AI 错误：%s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("AI 没有返回内容")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// Action is one of the supported writing tasks.
type Action string

const (
	ActionSummary  Action = "summary"
	ActionTitles   Action = "titles"
	ActionContinue Action = "continue"
	ActionPolish   Action = "polish"
	ActionSEODesc  Action = "seo_description"
)

// Prompts returns the system and user prompt for an action. Both come from
// BuiltinPrompts (the same definitions the prompt-template library exposes),
// with {{title}}, {{content}} and {{action}} filled in from the request.
func Prompts(action Action, title, content string) (string, string, error) {
	for _, p := range BuiltinPrompts {
		if p.Scene != action {
			continue
		}
		rep := strings.NewReplacer("{{title}}", title, "{{content}}", content, "{{action}}", string(action))
		return p.SystemPrompt, rep.Replace(p.UserPrompt), nil
	}
	return "", "", fmt.Errorf("不支持的 AI 动作：%s", action)
}
