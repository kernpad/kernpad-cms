package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// notifyDRFailoverWebhook posts a state transition event to an operator
// supplied endpoint so DNS / load-balancer automation can switch traffic when
// the backup target is unhealthy. Normal healthy runs stay silent; only the
// first failure and the recovery transition send a request.
func (s *Server) notifyDRFailoverWebhook(ctx context.Context, st map[string]string, run drRun, prevStatus string) {
	url := strings.TrimSpace(st["dr.failover_webhook"])
	if url == "" {
		return
	}
	event := ""
	if run.Status != "ok" && prevStatus != "fail" {
		event = "failover"
	} else if run.Status == "ok" && prevStatus == "fail" {
		event = "recovered"
	}
	if event == "" {
		return
	}
	body, err := json.Marshal(map[string]any{
		"event":       event,
		"status":      run.Status,
		"message":     run.Message,
		"target_name": run.TargetName,
		"target_url":  run.TargetURL,
		"backup":      run.Backup,
		"run_id":      run.ID,
		"time":        time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		if s.Logger != nil {
			s.Logger.Warn("dr failover webhook request failed", "err", err)
		}
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if s.Logger != nil {
			s.Logger.Warn("dr failover webhook failed", "event", event, "err", err)
		}
		return
	}
	_ = resp.Body.Close()
}
