package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// apiCDNPurge asks the configured CDN to purge a list of URLs. The provider
// contract is intentionally simple: POST JSON {"urls":[...]} with an optional
// bearer token. Cloudflare/阿里云/腾讯云的边缘函数都能适配这一形态。
func (s *Server) apiCDNPurge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URLs []string `json:"urls"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "请求格式不正确")
		return
	}
	settings := s.Store.Settings(r.Context())
	endpoint := strings.TrimSpace(settings["cdn.purge_url"])
	if endpoint == "" {
		writeError(w, http.StatusBadRequest, "not_configured", "未配置 CDN 刷新地址（设置 → 性能与缓存）")
		return
	}
	if len(req.URLs) == 0 {
		writeError(w, http.StatusBadRequest, "empty", "没有要刷新的地址")
		return
	}
	if len(req.URLs) > 200 {
		writeError(w, http.StatusBadRequest, "too_many", "单次最多刷新 200 个地址")
		return
	}
	body, _ := json.Marshal(map[string]any{"urls": req.URLs})
	reqHTTP, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_endpoint", err.Error())
		return
	}
	reqHTTP.Header.Set("Content-Type", "application/json")
	if token := strings.TrimSpace(settings["cdn.purge_token"]); token != "" {
		reqHTTP.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(reqHTTP)
	if err != nil {
		writeError(w, http.StatusBadGateway, "cdn_error", err.Error())
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, "cdn_error", fmt.Sprintf("CDN 返回 %d", resp.StatusCode))
		return
	}
	s.audit(r, "cdn.purge", "system", "", fmt.Sprintf("刷新 %d 个地址", len(req.URLs)))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(req.URLs)})
}
