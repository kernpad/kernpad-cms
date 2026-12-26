package server

import (
	"fmt"
	"net/http"
	"strings"
)

// apiStorageGuide returns copy-paste CDN origin guidance for the current
// storage mode. It is a static advisory response (no writes).
func (s *Server) apiStorageGuide(w http.ResponseWriter, r *http.Request) {
	cfg := s.storageConfig(r)
	mode := "local"
	if cfg.Ready() {
		if cfg.Private {
			mode = "private"
		} else {
			mode = "public"
		}
	}
	origin := strings.TrimRight(s.siteURL(r), "/")
	if mode != "local" {
		origin += "/media/proxy"
	}
	notes := []string{
		"CDN 回源地址必须是站点域名下的 /media/proxy，而不是对象存储 endpoint。",
		"回源 Host 必须保留为站点域名；私有桶的签名在服务端完成，CDN 不需要拿到 AccessKey。",
		"缓存 TTL 建议 5 分钟（代理响应的 max-age 也是 300 秒），更新图片后最多 5 分钟生效。",
		"不要开启“忽略源站缓存头”，否则会把 302 跳转也缓存住。",
	}
	cacheRules := []string{
		"/media/proxy/* 缓存 5 分钟，忽略 Cookie 与查询串中的临时参数。",
		"/themes/*、/assets/* 缓存 7 天并开启 gzip/br。",
		"/admin/* 与 /api/* 不缓存。",
	}
	nginx := `server {
    listen 443 ssl http2;
    server_name cdn.example.com;
    # 回源到源站，保留 Host
    location / {
        proxy_pass https://blog.example.com;
        proxy_set_header Host blog.example.com;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_ssl_server_name on;
        # 不缓存 302 与后台
        proxy_ignore_headers Set-Cookie;
    }
    location /media/proxy/ {
        proxy_pass https://blog.example.com;
        proxy_set_header Host blog.example.com;
        proxy_cache_valid 200 5m;
        add_header Cache-Control "public, max-age=300";
    }
}`
	if mode == "local" {
		notes = append(notes, "当前是本地存储，CDN 可直接回源站点静态目录，无需 /media/proxy。")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":        mode,
		"origin":      origin,
		"notes":       notes,
		"cache_rules": cacheRules,
		"nginx":       nginx,
		"hint":        fmt.Sprintf("在 CDN 控制台把回源地址填为 %s", origin),
	})
}
