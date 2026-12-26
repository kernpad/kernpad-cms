package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
)

func (s *Server) searchWizardRoutes(priv chi.Router) {
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/search-wizard", s.apiSearchWizard)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/search-wizard/apply", s.apiSearchWizardApply)
	priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/search-wizard/guide", s.apiSearchWizardGuide)
}

type searchWizardReq struct {
	Host    string `json:"host"`
	Key     string `json:"key"`
	Index   string `json:"index"`
	Auto    bool   `json:"auto"`
	Timeout string `json:"timeout"`
	Apply   bool   `json:"apply"`
	Reindex bool   `json:"reindex"`
}

func (s *Server) searchWizardStatus(ctx context.Context) map[string]any {
	cfg := s.meiliCfg(ctx)
	st := s.Store.Settings(ctx)
	out := map[string]any{
		"host": cfg.Host, "index": cfg.Index, "auto": cfg.Auto,
		"configured": cfg.Host != "", "ok": false, "documents": 0,
		"mode": "内置搜索（SQLite/MySQL/PostgreSQL）", "backend": strings.TrimSpace(st["search.backend"]),
		"synonyms": strings.TrimSpace(st["search.meili_synonyms"]),
		"timeout":  strings.TrimSpace(st["search.meili_timeout"]),
		"steps": []map[string]any{
			{"key": "deploy", "title": "部署 Meilisearch", "done": cfg.Host != "", "hint": "docker run -p 7700:7700 getmeili/meilisearch:v1.11"},
			{"key": "connect", "title": "连接并测试", "done": false, "hint": "保存地址与密钥后点击测试"},
			{"key": "index", "title": "创建索引与过滤规则", "done": false, "hint": "自动创建索引并写入设置"},
			{"key": "reindex", "title": "重建现有内容索引", "done": false, "hint": "把已有文章与页面同步到 Meilisearch"},
			{"key": "verify", "title": "前台搜索验证", "done": false, "hint": "在站内搜索框输入关键词验证"},
		},
	}
	var cn int
	if err := s.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_content WHERE status = 'published'`).Scan(&cn); err == nil {
		out["published_count"] = cn
	}
	if cfg.Host == "" {
		return out
	}
	code, _, err := s.meiliRequest(ctx, http.MethodGet, cfg.Host, cfg.Key, "/health", nil)
	if err == nil && code/100 == 2 {
		out["ok"] = true
	}
	code, data, err := s.meiliRequest(ctx, http.MethodGet, cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/stats", nil)
	if err == nil && code/100 == 2 {
		var stats struct {
			NumberOfDocuments int `json:"numberOfDocuments"`
		}
		if json.Unmarshal(data, &stats) == nil {
			out["documents"] = stats.NumberOfDocuments
		}
	}
	steps := out["steps"].([]map[string]any)
	if out["ok"].(bool) {
		steps[1]["done"] = true
		steps[0]["done"] = true
	}
	if docs, _ := out["documents"].(int); docs > 0 {
		steps[2]["done"] = true
		steps[3]["done"] = true
		steps[4]["done"] = true
	}
	return out
}

func (s *Server) apiSearchWizard(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.searchWizardStatus(r.Context()))
}

func (s *Server) apiSearchWizardGuide(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	base := s.baseURLFor(r.Context())
	guide := fmt.Sprintf(`# Kernpad 大规模检索向导（Meilisearch）

## 1. 启动服务
docker run -d --name kernpad-meili --restart unless-stopped -p 127.0.0.1:7700:7700 -e MEILI_MASTER_KEY=请替换为强随机密钥 -v meili_data:/meili_data getmeili/meilisearch:v1.11

## 2. 填写设置
- 地址：http://127.0.0.1:7700
- 密钥：与 MEILI_MASTER_KEY 一致
- 索引：kernpad（默认）
- 自动同步：开启
- 超时：3 秒（可选）

## 3. 初始化并重建
在后台「运维 → 检索向导」点击“测试连接”，再点击“应用并重建索引”。索引结构会自动创建：可搜索字段 title/content/excerpt/slug，过滤字段 status/type/lang，排序字段 updated_at。
同义词可在「设置 → 搜索」的 Meilisearch 同义词中按 “词 => 同义词1, 同义词2” 每行一条填写。

## 4. 验证
curl -s -H "Authorization: Bearer 你的密钥" %s/health
curl "%s/search?q=关键词"
前台搜索在 Meilisearch 不可用时会自动回退到内置搜索。
`, st["site.url"], strings.TrimRight(base, "/"))
	writeJSON(w, http.StatusOK, map[string]any{"markdown": guide, "base_url": base})
}

func (s *Server) apiSearchWizardApply(w http.ResponseWriter, r *http.Request) {
	var req searchWizardReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求内容不合法")
		return
	}
	host := strings.TrimRight(strings.TrimSpace(req.Host), "/")
	if host != "" {
		u, err := url.Parse(host)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			writeError(w, http.StatusBadRequest, "invalid_host", "Meilisearch 地址必须是 http/https 地址")
			return
		}
	}
	idx := strings.TrimSpace(strings.ToLower(req.Index))
	if idx == "" {
		idx = "kernpad"
	}
	var b strings.Builder
	for _, r := range idx {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 || b.Len() > 64 {
		writeError(w, http.StatusBadRequest, "invalid_index", "索引名只能包含字母数字、- 与 _，且不超过 64 个字符")
		return
	}
	timeout := strings.TrimSpace(req.Timeout)
	if timeout != "" {
		if sec, err := strconv.Atoi(timeout); err != nil || sec < 1 || sec > 120 {
			writeError(w, http.StatusBadRequest, "invalid_timeout", "超时必须在 1 到 120 秒之间")
			return
		}
	}
	results := []map[string]any{}
	stage := func(name string, ok bool, msg string) {
		results = append(results, map[string]any{"stage": name, "ok": ok, "message": msg})
	}

	kv := map[string]string{
		"search.meili_host":    host,
		"search.meili_index":   idx,
		"search.meili_timeout": timeout,
		"search.meili_auto":    map[bool]string{true: "1", false: "0"}[req.Auto],
	}
	if strings.TrimSpace(req.Key) != "" && strings.TrimSpace(req.Key) != "********" {
		kv["search.meili_key"] = strings.TrimSpace(req.Key)
	}
	if req.Apply {
		if err := s.Store.SetSettings(r.Context(), kv); err != nil {
			writeError(w, http.StatusInternalServerError, "settings_failed", err.Error())
			return
		}
		stage("settings", true, "设置已保存")
	} else {
		stage("settings", true, "设置未保存（仅测试）")
	}

	if host == "" {
		stage("connect", true, "未填写地址，将使用内置搜索")
		s.audit(r, "search.wizard_apply", "search", "meili", "大规模检索向导：未启用 Meilisearch")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results, "status": s.searchWizardStatus(r.Context())})
		return
	}

	// Use the freshly submitted key when testing without saving; otherwise use
	// the persisted (decrypted) settings through meiliCfg.
	probeCfg := s.meiliCfg(r.Context())
	probeHost := probeCfg.Host
	probeKey := probeCfg.Key
	if !req.Apply && host != "" {
		probeHost = host
		if strings.TrimSpace(req.Key) != "" && strings.TrimSpace(req.Key) != "********" {
			probeKey = strings.TrimSpace(req.Key)
		}
	}
	code, data, err := s.meiliRequest(r.Context(), http.MethodGet, probeHost, probeKey, "/health", nil)
	if err != nil || code/100 != 2 {
		msg := "连接 Meilisearch 失败"
		if err != nil {
			msg += "：" + err.Error()
		} else {
			msg += fmt.Sprintf("（HTTP %d）：%s", code, strings.TrimSpace(string(data)))
		}
		stage("connect", false, msg)
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "results": results, "status": s.searchWizardStatus(r.Context())})
		return
	}
	stage("connect", true, "Meilisearch 连接成功")

	if req.Apply {
		if err := s.meiliEnsureIndex(r.Context()); err != nil {
			stage("index", false, err.Error())
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "results": results, "status": s.searchWizardStatus(r.Context())})
			return
		}
		_ = s.meiliPutSettings(r.Context())
		stage("index", true, "索引配置已创建/更新")
		if req.Reindex {
			start := time.Now()
			n, err := s.meiliReindexAll(r.Context())
			if err != nil {
				stage("reindex", false, err.Error())
				writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "results": results, "status": s.searchWizardStatus(r.Context())})
				return
			}
			stage("reindex", true, fmt.Sprintf("已重建 %d 篇内容索引（%.1fs）", n, time.Since(start).Seconds()))
		}
	}
	ok := true
	for _, r := range results {
		if r["ok"] == false {
			ok = false
		}
	}
	s.audit(r, "search.wizard_apply", "search", "meili", "大规模检索向导应用")
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "results": results, "status": s.searchWizardStatus(r.Context())})
}

// meiliPutSettings pushes index-specific searchable/filterable/sortable fields.
// It is best-effort: older Meilisearch versions may reject one of the keys.
func (s *Server) meiliPutSettings(ctx context.Context) error {
	cfg := s.meiliCfg(ctx)
	if cfg.Host == "" {
		return nil
	}
	settings := map[string]any{
		"searchableAttributes": []string{"title", "content", "excerpt", "slug"},
		"filterableAttributes": []string{"status", "type", "lang"},
		"sortableAttributes":   []string{"updated_at"},
	}
	code, data, err := s.meiliRequest(ctx, http.MethodPatch, cfg.Host, cfg.Key, "/indexes/"+cfg.Index+"/settings", settings)
	if err != nil {
		return err
	}
	if code/100 != 2 {
		return fmt.Errorf("meilisearch settings %d: %s", code, strings.TrimSpace(string(data)))
	}
	return nil
}
