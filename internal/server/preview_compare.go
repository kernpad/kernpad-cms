package server

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"kernpad/internal/auth"
)

// themeForRequest resolves a theme override for the current request:
//   - ?kp_theme=current        → force the active theme (compare view)
//   - ?kp_theme=<id>           → preview that theme (editors only)
//   - cookie kp_preview_theme  → existing preview mode
func (s *Server) themeForRequest(r *http.Request) string {
	q := strings.TrimSpace(r.URL.Query().Get("kp_theme"))
	u := userFrom(r)
	if q == "current" {
		return ""
	}
	if q != "" {
		if u == nil || !auth.Can(u.Role, auth.PermThemeManage) {
			return ""
		}
		if s.Themes.Get(q) == nil {
			return ""
		}
		return q
	}
	return s.previewThemeID(r)
}

// handlePreviewCompare renders the active theme and the previewed theme side
// by side. Both frames are same-origin and inherit the session cookie.
func (s *Server) handlePreviewCompare(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if u == nil || !auth.Can(u.Role, auth.PermThemeManage) {
		http.Redirect(w, r, "/admin/login?next=/preview/compare", http.StatusSeeOther)
		return
	}
	active := s.Store.Settings(r.Context())["appearance.theme"]
	preview := s.themeForRequest(r)
	if preview == "" {
		preview = active
	}
	name := active
	if t := s.Themes.Get(preview); t != nil {
		name = t.Name
	}
	esc := html.EscapeString
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Robots-Tag", "noindex")
	fmt.Fprintf(w, `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>主题对比 · Kernpad</title>
<style>
  html,body{margin:0;height:100%%;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;background:#0f1220;color:#e8eaf6}
  header{display:flex;align-items:center;gap:16px;padding:10px 16px;border-bottom:1px solid #262a44}
  header strong{font-size:15px}
  header a{margin-left:auto;color:#a5b4fc;text-decoration:none}
  .grid{display:grid;grid-template-columns:1fr 1fr;gap:1px;height:calc(100%% - 49px);background:#262a44}
  .pane{display:flex;flex-direction:column;background:#fff;overflow:hidden}
  .pane h2{margin:0;padding:6px 10px;font-size:12.5px;font-weight:600;color:#374151;background:#f3f4f6;border-bottom:1px solid #e5e7eb;display:flex;gap:8px;align-items:center;flex:none}
  .pane h2 span{font-weight:400;color:#6b7280}
  .frame{flex:1;overflow:hidden;position:relative}
  /* 用 1280px 桌面视口渲染，再缩放塞进半屏，避免两侧都掉进移动端断点 */
  iframe{border:0;width:1280px;height:2400px;transform:scale(0.44);transform-origin:0 0;background:#fff}
  @media (max-width:820px){.grid{grid-template-columns:1fr;height:auto}.pane{height:70vh}iframe{width:820px;transform:scale(0.46)}}
</style></head><body>
<header><strong>主题对比</strong><span>左：当前「%s」 · 右：预览「%s」</span>
<a href="/preview/exit">退出预览</a></header>
<div class="grid">
  <div class="pane"><h2>当前主题 <span>%s</span></h2><div class="frame"><iframe src="/?kp_theme=current" title="当前主题"></iframe></div></div>
  <div class="pane"><h2>预览主题 <span>%s</span></h2><div class="frame"><iframe src="/?kp_theme=%s" title="预览主题"></iframe></div></div>
</div></body></html>`,
		esc(active), esc(name), esc(active), esc(name), esc(preview))
}
