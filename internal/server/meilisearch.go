package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

type meiliCfg struct {
	Host  string
	Key   string
	Index string
	Auto  bool
}

func (s *Server) meiliCfg(ctx context.Context) meiliCfg {
	st := s.Store.Settings(ctx)
	host := strings.TrimRight(strings.TrimSpace(st["search.meili_host"]), "/")
	if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = ""
	}
	idx := strings.TrimSpace(st["search.meili_index"])
	if idx == "" {
		idx = "kernpad"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(idx) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 || b.Len() > 64 {
		b.Reset()
		b.WriteString("kernpad")
	}
	return meiliCfg{Host: host, Key: strings.TrimSpace(st["search.meili_key"]),
		Index: b.String(), Auto: st["search.meili_auto"] != "0"}
}

func (s *Server) meiliRequest(ctx context.Context, method, host, key, path string, body any) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, host+path, rdr)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	cl := &http.Client{Timeout: 10 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

// meiliWaitTask waits for an asynchronous Meilisearch task returned by a
// mutating API call. Some older/embedded endpoints respond synchronously
// without a taskUid; in that case this is a no-op.
func (s *Server) meiliWaitTask(ctx context.Context, cfg meiliCfg, data []byte) error {
	var task struct {
		TaskUID int64 `json:"taskUid"`
	}
	if json.Unmarshal(data, &task) != nil || task.TaskUID <= 0 {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		code, body, err := s.meiliRequest(waitCtx, http.MethodGet, cfg.Host, cfg.Key,
			fmt.Sprintf("/tasks/%d", task.TaskUID), nil)
		if err != nil {
			return err
		}
		if code/100 != 2 {
			return fmt.Errorf("meilisearch task %d: HTTP %d: %s", task.TaskUID, code, strings.TrimSpace(string(body)))
		}
		var status struct {
			Status string `json:"status"`
			Error  any    `json:"error"`
		}
		if json.Unmarshal(body, &status) == nil {
			switch status.Status {
			case "succeeded":
				return nil
			case "failed", "canceled":
				return fmt.Errorf("meilisearch task %d %s: %v", task.TaskUID, status.Status, status.Error)
			}
		}
		select {
		case <-waitCtx.Done():
			return waitCtx.Err()
		case <-ticker.C:
		}
	}
}

func meiliDoc(c *model.Content) map[string]any {
	return map[string]any{
		"id": c.ID, "title": c.Title, "slug": c.Slug, "type": c.Type,
		"excerpt": c.Excerpt, "status": c.Status, "lang": c.Lang,
		"content": c.ContentRaw, "updated_at": c.UpdatedAt.Unix(),
	}
}

func (s *Server) meiliSyncContent(ctx context.Context, c *model.Content) error {
	if c == nil {
		return nil
	}
	cfg := s.meiliCfg(ctx)
	if cfg.Host == "" {
		return nil
	}
	if c.Status != model.ContentPublished {
		return s.meiliDeleteContent(ctx, c.ID)
	}
	code, data, err := s.meiliRequest(ctx, http.MethodPost,
		cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/documents?primaryKey=id", []map[string]any{meiliDoc(c)})
	if err != nil {
		return err
	}
	if code/100 != 2 {
		return fmt.Errorf("meilisearch %d: %s", code, strings.TrimSpace(string(data)))
	}
	return s.meiliWaitTask(ctx, cfg, data)
}

func (s *Server) meiliDeleteContent(ctx context.Context, id string) error {
	cfg := s.meiliCfg(ctx)
	if cfg.Host == "" || id == "" {
		return nil
	}
	code, data, err := s.meiliRequest(ctx, http.MethodDelete,
		cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/documents/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	if code/100 != 2 && code != http.StatusNotFound {
		return fmt.Errorf("meilisearch %d: %s", code, strings.TrimSpace(string(data)))
	}
	return s.meiliWaitTask(ctx, cfg, data)
}

func (s *Server) meiliEnsureIndex(ctx context.Context) error {
	cfg := s.meiliCfg(ctx)
	if cfg.Host == "" {
		return nil
	}
	// Meilisearch creates indexes with POST /indexes; PUT on an index path is
	// not part of the HTTP API. Check first so re-applying settings is
	// idempotent.
	code, data, err := s.meiliRequest(ctx, http.MethodGet, cfg.Host, cfg.Key, "/indexes/"+cfg.Index, nil)
	if err != nil {
		return err
	}
	if code/100 != 2 {
		if code != http.StatusNotFound && !strings.Contains(strings.ToLower(string(data)), "index_not_found") {
			return fmt.Errorf("meilisearch %d: %s", code, strings.TrimSpace(string(data)))
		}
		code, data, err = s.meiliRequest(ctx, http.MethodPost, cfg.Host, cfg.Key, "/indexes",
			map[string]any{"uid": cfg.Index, "primaryKey": "id"})
		if err != nil {
			return err
		}
		if code/100 != 2 && !strings.Contains(strings.ToLower(string(data)), "already_exists") {
			return fmt.Errorf("meilisearch %d: %s", code, strings.TrimSpace(string(data)))
		}
		if err := s.meiliWaitTask(ctx, cfg, data); err != nil {
			return err
		}
	}
	settings := map[string]any{
		"searchableAttributes": []string{"title", "excerpt", "content"},
		"filterableAttributes": []string{"status", "type", "lang"},
		"typoTolerance":        map[string]any{"enabled": true},
	}
	if syn := meiliSynonyms(s.Store.Settings(ctx)["search.meili_synonyms"]); len(syn) > 0 {
		settings["synonyms"] = syn
	}
	code, data, err = s.meiliRequest(ctx, http.MethodPatch, cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/settings", settings)
	if err != nil {
		return err
	}
	if code/100 != 2 {
		return fmt.Errorf("meilisearch settings %d: %s", code, strings.TrimSpace(string(data)))
	}
	_ = s.meiliWaitTask(ctx, cfg, data)
	return nil
}

// meiliSynonyms parses lines such as "kernpad,克恩便笺,keren" into the
// Meilisearch synonyms map where every term expands to the others.
func meiliSynonyms(raw string) map[string][]string {
	out := make(map[string][]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var terms []string
		seen := map[string]bool{}
		for _, t := range strings.Split(line, ",") {
			t = strings.TrimSpace(t)
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			terms = append(terms, t)
		}
		if len(terms) < 2 {
			continue
		}
		for _, t := range terms {
			var others []string
			for _, o := range terms {
				if o != t {
					others = append(others, o)
				}
			}
			out[t] = others
		}
	}
	return out
}

func (s *Server) meiliSyncContentAsync(c *model.Content) {
	if c == nil {
		return
	}
	cfg := s.meiliCfg(context.Background())
	if cfg.Host == "" || !cfg.Auto {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := s.meiliSyncContent(ctx, c); err != nil && s.Logger != nil {
			s.Logger.Warn("meili sync failed", "id", c.ID, "err", err)
		}
	}()
}

func (s *Server) meiliDeleteAsync(id string) {
	cfg := s.meiliCfg(context.Background())
	if cfg.Host == "" || !cfg.Auto {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := s.meiliDeleteContent(ctx, id); err != nil && s.Logger != nil {
			s.Logger.Warn("meili delete failed", "id", id, "err", err)
		}
	}()
}

func (s *Server) meiliReindexAll(ctx context.Context) (int, error) {
	cfg := s.meiliCfg(ctx)
	if cfg.Host == "" {
		return 0, fmt.Errorf("未配置 Meilisearch 地址")
	}
	if err := s.meiliEnsureIndex(ctx); err != nil {
		return 0, err
	}
	published := make(map[string]bool)
	total := 0
	page := 1
	for {
		items, count, err := s.Store.ListContent(ctx, store.ContentFilter{Page: page, Size: 200, Sort: "oldest"})
		if err != nil {
			return total, err
		}
		if len(items) == 0 {
			break
		}
		batch := make([]map[string]any, 0, len(items))
		for _, c := range items {
			if c.Status != model.ContentPublished {
				continue
			}
			published[c.ID] = true
			batch = append(batch, meiliDoc(c))
		}
		if len(batch) > 0 {
			code, data, err := s.meiliRequest(ctx, http.MethodPost, cfg.Host, cfg.Key,
				"/indexes/"+cfg.Index+"/documents?primaryKey=id", batch)
			if err != nil {
				return total, err
			}
			if code/100 != 2 {
				return total, fmt.Errorf("meilisearch %d: %s", code, strings.TrimSpace(string(data)))
			}
			if err := s.meiliWaitTask(ctx, cfg, data); err != nil {
				return total, err
			}
			total += len(batch)
		}
		if page*200 >= count {
			break
		}
		page++
	}
	// Remove stale documents that are no longer published.
	code, data, err := s.meiliRequest(ctx, http.MethodGet, cfg.Host, cfg.Key,
		"/indexes/"+cfg.Index+"/documents?limit=1000&fields=id", nil)
	if err == nil && code/100 == 2 {
		var out struct {
			Results []struct {
				ID string `json:"id"`
			} `json:"results"`
		}
		if json.Unmarshal(data, &out) == nil {
			var stale []string
			for _, d := range out.Results {
				if d.ID != "" && !published[d.ID] {
					stale = append(stale, d.ID)
				}
			}
			if len(stale) > 0 {
				code, data, err := s.meiliRequest(ctx, http.MethodPost, cfg.Host, cfg.Key,
					"/indexes/"+cfg.Index+"/documents/delete-batch", stale)
				if err == nil && code/100 == 2 {
					_ = s.meiliWaitTask(ctx, cfg, data)
				}
			}
		}
	}
	return total, nil
}

func (s *Server) meiliSearchV13(ctx context.Context, q string, limit int) ([]store.SearchHit, bool) {
	cfg := s.meiliCfg(ctx)
	if cfg.Host == "" {
		return nil, false
	}
	body := map[string]any{"q": q, "limit": limit, "attributesToRetrieve": []string{"id"}}
	code, data, err := s.meiliRequest(ctx, http.MethodPost, cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/search", body)
	if err != nil || code/100 != 2 {
		return nil, false
	}
	var out struct {
		Hits []map[string]any `json:"hits"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false
	}
	hits := make([]store.SearchHit, 0, len(out.Hits))
	seen := make(map[string]bool)
	for _, h := range out.Hits {
		id, _ := h["id"].(string)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		c, err := s.Store.ContentByID(ctx, id)
		if err != nil || c.Status != model.ContentPublished {
			continue
		}
		snip := c.Excerpt
		if snip == "" {
			snip = c.ContentRaw
			if rs := []rune(snip); len(rs) > 140 {
				snip = string(rs[:140]) + "…"
			}
		}
		hits = append(hits, store.SearchHit{Content: c, Snippet: snip})
		if len(hits) >= limit {
			break
		}
	}
	return hits, true
}

func (s *Server) meiliRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/search/meili/status", s.apiMeiliStatus)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/search/meili/test", s.apiMeiliTest)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/search/meili/reindex", s.apiMeiliReindex)
}

func (s *Server) apiMeiliStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.meiliCfg(r.Context())
	out := map[string]any{"configured": cfg.Host != "", "enabled": cfg.Auto, "index": cfg.Index, "ok": false}
	if cfg.Host == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	code, _, err := s.meiliRequest(r.Context(), http.MethodGet, cfg.Host, cfg.Key, "/health", nil)
	if err == nil && code/100 == 2 {
		out["ok"] = true
	}
	code, data, err := s.meiliRequest(r.Context(), http.MethodGet, cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/stats", nil)
	if err == nil && code/100 == 2 {
		var stats struct {
			NumberOfDocuments int `json:"numberOfDocuments"`
		}
		if json.Unmarshal(data, &stats) == nil {
			out["documents"] = stats.NumberOfDocuments
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiMeiliTest(w http.ResponseWriter, r *http.Request) {
	cfg := s.meiliCfg(r.Context())
	if cfg.Host == "" {
		writeError(w, http.StatusBadRequest, "not_configured", "请先填写 Meilisearch 地址并保存设置")
		return
	}
	code, data, err := s.meiliRequest(r.Context(), http.MethodGet, cfg.Host, cfg.Key, "/health", nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "meili_failed", "连接 Meilisearch 失败："+err.Error())
		return
	}
	if code/100 != 2 {
		writeError(w, http.StatusBadGateway, "meili_failed", fmt.Sprintf("Meilisearch 返回 %d：%s", code, strings.TrimSpace(string(data))))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": strings.TrimSpace(string(data))})
}

func (s *Server) apiMeiliReindex(w http.ResponseWriter, r *http.Request) {
	n, err := s.meiliReindexAll(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "reindex_failed", err.Error())
		return
	}
	s.audit(r, "search.meili.reindex", "search", "meili", fmt.Sprintf("重建 Meilisearch 索引，共 %d 篇", n))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "indexed": n})
}
