package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// IMChannel is one webhook target (企业微信 / 飞书 / 钉钉 群机器人).
type IMChannel struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// alertChannelResult is the per-channel result of the last alert probe.
type alertChannelResult struct {
	Type       string `json:"type"`
	Endpoint   string `json:"endpoint"`
	OK         bool   `json:"ok"`
	Checked    bool   `json:"checked"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
	CheckedAt  string `json:"checked_at,omitempty"`
}

// parseIMChannels reads notifications.im_channels (JSON array).
func parseIMChannels(raw string) []IMChannel {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var list []IMChannel
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil
	}
	out := list[:0]
	for _, c := range list {
		c.Type = strings.ToLower(strings.TrimSpace(c.Type))
		c.URL = strings.TrimSpace(c.URL)
		if c.URL == "" || (c.Type != "wecom" && c.Type != "feishu" && c.Type != "dingtalk") {
			continue
		}
		out = append(out, c)
	}
	return out
}

// imPayload builds the provider-specific JSON body for a text message.
func imPayload(kind, text string) []byte {
	switch kind {
	case "wecom":
		b, _ := json.Marshal(map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": text}})
		return b
	case "feishu":
		b, _ := json.Marshal(map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": text},
		})
		return b
	default: // dingtalk
		b, _ := json.Marshal(map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": "Kernpad",
				"text":  text,
			},
		})
		return b
	}
}

// sendIM posts a message to every configured channel; errors are aggregated and
// logged but never block the caller's main flow.
func (s *Server) sendIM(ctx context.Context, text string) error {
	_, err := s.sendIMDetailed(ctx, text, true)
	return err
}

// sendIMDetailed posts to every configured channel and returns per-channel
// results. When remember is true the latest result becomes the health view.
func (s *Server) sendIMDetailed(ctx context.Context, text string, remember bool) ([]alertChannelResult, error) {
	st := s.Store.Settings(ctx)
	channels := parseIMChannels(st["notifications.im_channels"])
	results := make([]alertChannelResult, 0, len(channels))
	if len(channels) == 0 {
		if remember {
			s.alertHealthMu.Lock()
			s.alertHealth = nil
			s.alertHealthMu.Unlock()
		}
		return results, nil
	}
	client := &http.Client{Timeout: 8 * time.Second}
	var errs []string
	for _, c := range channels {
		res := alertChannelResult{Type: c.Type, Endpoint: maskWebhook(c.URL), Checked: true, CheckedAt: time.Now().Format(time.RFC3339)}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(imPayload(c.Type, text)))
		if err != nil {
			errs = append(errs, err.Error())
			res.Error = err.Error()
			results = append(results, res)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", c.Type, err))
			res.Error = err.Error()
			results = append(results, res)
			continue
		}
		res.StatusCode = resp.StatusCode
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			errs = append(errs, fmt.Sprintf("%s: HTTP %d", c.Type, resp.StatusCode))
			res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		} else {
			res.OK = true
		}
		results = append(results, res)
	}
	if remember {
		s.alertHealthMu.Lock()
		s.alertHealth = append([]alertChannelResult(nil), results...)
		s.alertHealthMu.Unlock()
	}
	if len(errs) > 0 {
		return results, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return results, nil
}

func maskWebhook(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "webhook"
	}
	return u.Scheme + "://" + u.Host + "/…"
}

// alertChannelView returns the last probe results when available; otherwise it
// lists configured channels as unchecked so the UI can prompt a test.
func (s *Server) alertChannelView(ctx context.Context) []alertChannelResult {
	s.alertHealthMu.Lock()
	cached := append([]alertChannelResult(nil), s.alertHealth...)
	s.alertHealthMu.Unlock()
	if len(cached) > 0 {
		return cached
	}
	channels := parseIMChannels(s.Store.Settings(ctx)["notifications.im_channels"])
	out := make([]alertChannelResult, 0, len(channels))
	for _, c := range channels {
		out = append(out, alertChannelResult{Type: c.Type, Endpoint: maskWebhook(c.URL), Checked: false})
	}
	return out
}

// notifyIMAsync sends in the background so page requests stay fast.
func (s *Server) notifyIMAsync(text string) {
	if strings.TrimSpace(s.Store.Settings(context.Background())["notifications.im_channels"]) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if err := s.sendIM(ctx, text); err != nil {
			s.Logger.Warn("IM 通知失败", "err", err)
		}
	}()
}
