package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/model"
)

var (
	outLinkRE   = regexp.MustCompile(`(?i)<a[^>]+href=["'](https?://[^"']+)["']`)
	wmLinkTagRE = regexp.MustCompile(`(?is)<link[^>]+rel=["'][^"']*webmention[^"']*["'][^>]*>`)
	wmHrefRE    = regexp.MustCompile(`(?i)href=["']([^"']+)["']`)
	wmHeaderRE  = regexp.MustCompile(`(?i)<([^>]+)>\s*;[^,]*rel\s*=\s*"?[^";,]*webmention`)
)

func (s *Server) webmentionMaxTargets(ctx context.Context) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s.Store.Settings(ctx)["webmention.max_targets"]))
	if n <= 0 || n > 50 {
		return 10
	}
	return n
}

// enqueueWebmentionSend schedules outbound webmention discovery/sending for a
// published piece of content. It is a no-op when the feature or site URL is
// not configured.
func (s *Server) enqueueWebmentionSend(ctx context.Context, contentID string) {
	st := s.Store.Settings(ctx)
	if st["webmention.send_enabled"] != "1" {
		return
	}
	if s.baseURLFor(ctx) == "" {
		return
	}
	if _, err := s.Store.CreateJob(ctx, "webmention.send", map[string]any{"id": contentID, "attempt": 0}, time.Now()); err != nil {
		s.Logger.Warn("enqueue webmention job failed", "err", err)
	}
}

// outgoingWebmentionTargets extracts unique external http(s) links from HTML.
func outgoingWebmentionTargets(html, sourceBase string, max int) []string {
	var out []string
	seen := map[string]bool{}
	baseHost := ""
	if u, err := url.Parse(sourceBase); err == nil {
		baseHost = strings.ToLower(u.Host)
	}
	for _, m := range outLinkRE.FindAllStringSubmatch(html, -1) {
		raw := strings.TrimSpace(m[1])
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		u.Fragment = ""
		key := u.String()
		if strings.EqualFold(u.Host, baseHost) || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
		if len(out) >= max {
			break
		}
	}
	return out
}

// discoverWebmentionEndpoint finds an endpoint from Link headers or HTML.
func discoverWebmentionEndpoint(target string, h http.Header, body []byte) string {
	base, err := url.Parse(target)
	if err != nil {
		return ""
	}
	for _, lh := range h.Values("Link") {
		if m := wmHeaderRE.FindStringSubmatch(lh); len(m) > 1 {
			if u, err := base.Parse(strings.TrimSpace(m[1])); err == nil {
				return u.String()
			}
		}
	}
	if tag := wmLinkTagRE.Find(body); tag != nil {
		if m := wmHrefRE.FindSubmatch(tag); len(m) > 1 {
			if u, err := base.Parse(strings.TrimSpace(string(m[1]))); err == nil {
				return u.String()
			}
		}
	}
	return ""
}

// executeWebmentionSend discovers endpoints on outgoing links and sends
// source/target notifications. Failed targets are retried with a new job.
func (s *Server) executeWebmentionSend(ctx context.Context, payloadRaw string) error {
	var payload struct {
		ID      string `json:"id"`
		Attempt int    `json:"attempt"`
	}
	if err := json.Unmarshal([]byte(payloadRaw), &payload); err != nil {
		return fmt.Errorf("payload 解析失败：%w", err)
	}
	if strings.TrimSpace(payload.ID) == "" {
		return errors.New("payload 缺少 id")
	}
	c, err := s.Store.ContentByID(ctx, payload.ID)
	if err != nil {
		return err
	}
	base := s.baseURLFor(ctx)
	if base == "" {
		return errors.New("站点地址未配置（设置 → 常规 → 站点地址）")
	}
	source := strings.TrimRight(base, "/") + c.URL()
	targets := outgoingWebmentionTargets(c.ContentHTML, source, s.webmentionMaxTargets(ctx))
	if len(targets) == 0 {
		return nil
	}
	client := &http.Client{Timeout: 8 * time.Second}
	var failed []string
	sent := 0
	for _, target := range targets {
		if err := s.checkOutbound(ctx, target); err != nil {
			s.Logger.Warn("webmention target blocked", "target", target, "err", err)
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Kernpad/"+s.Version)
		resp, err := client.Do(req)
		if err != nil {
			failed = append(failed, target)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()
		ep := discoverWebmentionEndpoint(target, resp.Header, body)
		if ep == "" {
			continue
		}
		if err := s.checkOutbound(ctx, ep); err != nil {
			continue
		}
		form := url.Values{"source": {source}, "target": {target}}
		sreq, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, strings.NewReader(form.Encode()))
		if err != nil {
			failed = append(failed, target)
			continue
		}
		sreq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		sreq.Header.Set("User-Agent", "Kernpad/"+s.Version)
		sresp, err := client.Do(sreq)
		if err != nil {
			failed = append(failed, target)
			continue
		}
		io.Copy(io.Discard, io.LimitReader(sresp.Body, 4096))
		sresp.Body.Close()
		if sresp.StatusCode >= 200 && sresp.StatusCode < 300 {
			sent++
		} else {
			failed = append(failed, target)
		}
	}
	s.Logger.Info("webmention send finished", "content", c.ID, "targets", len(targets), "sent", sent, "failed", len(failed))
	_ = s.Store.Audit(ctx, &model.Audit{
		Username: "系统", Action: "webmention.send", ObjectType: "content", ObjectID: c.ID,
		Detail: fmt.Sprintf("外发 Webmention：成功 %d，失败 %d", sent, len(failed)), IP: "", UA: "",
	})
	if len(failed) > 0 && payload.Attempt < 3 {
		_, _ = s.Store.CreateJob(ctx, "webmention.send",
			map[string]any{"id": c.ID, "attempt": payload.Attempt + 1},
			time.Now().Add(time.Duration(payload.Attempt+1)*15*time.Minute))
	}
	return nil
}

// apiWebmentionSend queues an outbound webmention job for one content item, or
// for all published content when id is empty.
func (s *Server) apiWebmentionSend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	_ = decodeJSON(r, &req)
	var ids []string
	if strings.TrimSpace(req.ID) != "" {
		ids = []string{strings.TrimSpace(req.ID)}
	} else {
		posts, _ := s.Store.PublishedPostsAll(r.Context(), 500)
		pages, _ := s.Store.PublishedPagesAll(r.Context())
		for _, c := range append(posts, pages...) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"queued": 0})
		return
	}
	now := time.Now()
	queued := 0
	for _, id := range ids {
		if _, err := s.Store.CreateJob(r.Context(), "webmention.send", map[string]any{"id": id, "attempt": 0}, now); err == nil {
			queued++
		}
	}
	s.audit(r, "webmention.send.queue", "content", req.ID, fmt.Sprintf("排队外发 Webmention，共 %d 条", queued))
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued})
}
