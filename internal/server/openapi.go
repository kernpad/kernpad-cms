package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
)

var openAPICache struct {
	sync.Once
	body []byte
}

// openAPISpec walks the mounted chi router and emits a compact OpenAPI 3.0
// document. It intentionally keeps schemas generic: the goal is a truthful,
// always-in-sync route inventory for tooling, not hand-maintained models.
func (s *Server) openAPISpec() []byte {
	openAPICache.Do(func() {
		paths := map[string]map[string]any{}
		_ = chi.Walk(s.router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if !strings.HasPrefix(route, "/api/") && !strings.HasPrefix(route, "/admin") {
				return nil
			}
			item, ok := paths[route]
			if !ok {
				item = map[string]any{}
				paths[route] = item
			}
			op := map[string]any{
				"summary":     strings.ToUpper(method) + " " + route,
				"operationId": strings.ToLower(method) + strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_").Replace(route),
				"tags":        []string{tagFor(route)},
				"responses": map[string]any{
					"200": map[string]any{"description": "OK"},
					"400": map[string]any{"description": "请求不合法"},
					"401": map[string]any{"description": "未登录"},
					"403": map[string]any{"description": "无权限"},
					"404": map[string]any{"description": "不存在"},
				},
			}
			if requiresAuth(route) {
				op["security"] = []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}
			}
			item[strings.ToLower(method)] = op
			return nil
		})
		doc := map[string]any{
			"openapi": "3.0.3",
			"info": map[string]any{
				"title":       "Kernpad API",
				"version":     s.Version,
				"description": "由运行中的路由表自动生成；字段级 schema 见 docs/API.md。",
			},
			"servers": []map[string]string{{"url": "/api/v1"}},
			"components": map[string]any{
				"securitySchemes": map[string]any{
					"cookieAuth": map[string]any{"type": "apiKey", "in": "cookie", "name": "kp_session"},
					"bearerAuth": map[string]any{"type": "http", "scheme": "bearer"},
				},
			},
			"paths": paths,
		}
		openAPICache.body, _ = json.MarshalIndent(doc, "", "  ")
	})
	return openAPICache.body
}

func tagFor(route string) string {
	parts := strings.Split(strings.Trim(route, "/"), "/")
	for i, p := range parts {
		if p == "api" && i+2 < len(parts) {
			return parts[i+2]
		}
		if p == "admin" && i+1 < len(parts) {
			return "admin"
		}
	}
	return "misc"
}

func requiresAuth(route string) bool {
	public := []string{"/api/v1/auth/login", "/api/v1/auth/install", "/api/v1/auth/status",
		"/api/v1/comments/captcha", "/api/v1/ops/smoke/report", "/api/v1/version", "/api/v1/openapi.json"}
	for _, p := range public {
		if route == p {
			return false
		}
	}
	if strings.HasPrefix(route, "/admin/login") {
		return false
	}
	return true
}

// apiOpenAPI serves the generated document.
func (s *Server) apiOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(s.openAPISpec())
}
