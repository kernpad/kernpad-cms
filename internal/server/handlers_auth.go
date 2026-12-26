package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

var allPerms = []string{
	auth.PermContentCreate, auth.PermContentUpdateOwn, auth.PermContentUpdateAny,
	auth.PermContentPublish, auth.PermContentApprove, auth.PermContentSubmit, auth.PermContentDelete, auth.PermContentPurge, auth.PermContentDraft,
	auth.PermUserManage, auth.PermSettingsWrite, auth.PermThemeManage, auth.PermPluginInstall,
	auth.PermPluginManage, auth.PermAuditRead, auth.PermMediaManage, auth.PermBackupRun,
	auth.PermCommentModerate, auth.PermTaxonomyManage, auth.PermStatsRead, auth.PermSystemSuper,
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

func (s *Server) permsFor(u *model.User) []string {
	out := make([]string, 0, len(allPerms))
	for _, p := range allPerms {
		if auth.Can(u.Role, p) {
			out = append(out, p)
		}
	}
	return out
}

// --- install ---

func (s *Server) apiInstallStatus(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	installed := st["site.installed"] == "1"
	resp := map[string]any{
		"installed":  installed,
		"version":    s.Version,
		"site_title": st["site.title"],
	}
	if !installed {
		resp["themes"] = s.themeSummaries("")
	}
	writeJSON(w, http.StatusOK, resp)
}

type installReq struct {
	SiteTitle string `json:"site_title"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Sample    bool   `json:"sample"`
}

func (s *Server) apiInstall(w http.ResponseWriter, r *http.Request) {
	if s.Store.Settings(r.Context())["site.installed"] == "1" {
		writeError(w, http.StatusConflict, "already_installed", "站点已安装完成")
		return
	}
	var req installReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := s.install(r.Context(), req.SiteTitle, req.Username, req.Email, req.Password, req.Sample); err != nil {
		writeError(w, http.StatusBadRequest, "install_failed", err.Error())
		return
	}
	s.audit(r, "install", "site", "", "站点初始化完成")
	writeJSON(w, http.StatusOK, map[string]any{"installed": true})
}

func (s *Server) install(ctx context.Context, siteTitle, username, email, password string, sample bool) error {
	siteTitle = strings.TrimSpace(siteTitle)
	if siteTitle == "" {
		siteTitle = "Kernpad"
	}
	if !usernameRe.MatchString(username) {
		return errors.New("用户名需为 3-32 位字母、数字或 _ . -")
	}
	if len([]rune(password)) < 8 {
		return errors.New("密码至少 8 位")
	}
	if email != "" && !strings.Contains(email, "@") {
		return errors.New("邮箱格式不正确")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	u := &model.User{
		Username: username, Email: email, PasswordHash: hash,
		DisplayName: username, Role: model.RoleSuperAdmin, Status: "active",
	}
	if err := s.Store.CreateUser(ctx, u); err != nil {
		return fmt.Errorf("创建管理员失败：%w", err)
	}
	kv := map[string]string{
		"site.installed":            "1",
		"site.title":                siteTitle,
		"site.tagline":              "安静地写，长久地存",
		"site.description":          siteTitle + "，一个专注写作与长期保存的内容站点。",
		"appearance.theme":          "nova",
		"appearance.admin_link":     "1",
		"footer.show_icp":           "1",
		"footer.show_police":        "1",
		"footer.show_copy":          "1",
		"footer.show_social":        "1",
		"beian.copyright":           "© " + siteTitle,
		"admin.onboarded":           "0",
		"comments.require_approval": "1",
		"comments.subscribe":        "1",
	}
	if err := s.Store.SetSettings(ctx, kv); err != nil {
		return err
	}
	if sample {
		if err := s.seedSample(ctx, u.ID); err != nil {
			s.Logger.Warn("sample seed failed", "err", err)
		}
	}
	return nil
}

func (s *Server) seedSample(ctx context.Context, authorID string) error {
	cats := map[string]string{}
	for _, name := range []string{"产品", "教程"} {
		t := &model.Taxonomy{Kind: "category", Name: name, Slug: slugifyName(name), Description: name + "相关内容"}
		if err := s.Store.CreateTaxonomy(ctx, t); err != nil {
			return err
		}
		cats[name] = t.ID
	}
	tagIDs := map[string]string{}
	for _, name := range []string{"Kernpad", "开始"} {
		t := &model.Taxonomy{Kind: "tag", Name: name, Slug: slugifyName(name)}
		if err := s.Store.CreateTaxonomy(ctx, t); err != nil {
			return err
		}
		tagIDs[name] = t.ID
	}
	pages := []struct{ title, slug, body string }{
		{"关于我们", "about", "Kernpad 是一个把内容放在第一位的建站工具。\n\n## 我们相信\n\n- 内容应该被长久保存\n- 写作应该安静、专注\n- 站点应该属于你自己\n\n你可以在这里介绍团队、历史与联系方式。"},
		{"使用指南", "guide", "## 从这里开始\n\n1. 在后台「内容 → 文章」写第一篇\n2. 在「外观 → 主题设置」调整首页\n3. 在「设置 → 备案与页脚」填写备案号\n\n> 提示：编辑器支持 Markdown，按 `Ctrl + S` 保存。"},
	}
	for i, p := range pages {
		c := &model.Content{Type: "page", Slug: p.slug, Title: p.title, ContentRaw: p.body,
			Status: model.ContentPublished, AuthorID: authorID, SortOrder: i, Template: "page.html"}
		c.ContentHTML = s.renderBody(ctx, p.body, p.title, p.slug)
		if err := s.Store.CreateContent(ctx, c); err != nil {
			return err
		}
		if err := s.Store.SetContentStatus(ctx, c.ID, model.ContentPublished); err != nil {
			return err
		}
	}
	posts := []struct {
		title, slug, excerpt, body string
		cat, tag                   string
	}{
		{"你好，世界", "hello-world", "这是你的第一篇文章。删掉它，或者把它改成你自己的故事。",
			"欢迎来到 **Kernpad**。\n\n这是一段示例内容，用来展示排版：\n\n## 标题层级\n\n正文使用舒适的阅读宽度与行高，代码块会保留等宽字体：\n\n```go\nfmt.Println(\"hello, kernpad\")\n```\n\n## 引用与列表\n\n> 好的工具应该让你感觉不到它的存在。\n\n- 支持 Markdown\n- 支持草稿与定时发布\n- 支持版本历史\n", "教程", "开始"},
		{"为什么选择自托管", "why-self-host", "数据在自己手里，迁移不再求人。",
			"把内容放在自己的服务器上，意味着：\n\n1. **所有权**：数据库文件就是你的全部内容\n2. **可迁移**：一条导出命令带走所有数据\n3. **可持续**：单二进制，十年后仍能跑起来\n\nKernpad 默认使用 SQLite，备份只需要复制一个文件。\n", "产品", "Kernpad"},
	}
	for _, p := range posts {
		c := &model.Content{Type: "post", Slug: p.slug, Title: p.title, Excerpt: p.excerpt,
			ContentRaw: p.body, Status: model.ContentDraft, AuthorID: authorID, Template: "post.html",
			Categories: []model.Taxonomy{{ID: cats[p.cat]}}, Tags: []model.Taxonomy{{ID: tagIDs[p.tag]}}}
		c.ContentHTML = s.renderBody(ctx, p.body, p.title, p.slug)
		if err := s.Store.CreateContent(ctx, c); err != nil {
			return err
		}
		if err := s.Store.SetContentStatus(ctx, c.ID, model.ContentPublished); err != nil {
			return err
		}
	}
	return nil
}

// renderBody runs Markdown, then plugin filters, then a final sanitize pass.
func (s *Server) renderBody(ctx context.Context, raw, title, slug string) string {
	html := markdownRender(raw)
	if s.Plugins != nil {
		html = s.Plugins.FilterContentHTML(ctx, html, title, slug)
	}
	return markdownSanitize(html)
}

// --- auth ---

type loginReq struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	Code        string `json:"code"`
	Challenge   string `json:"challenge"`
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
}

func (s *Server) apiLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	ip := clientIP(r)
	key := "login:" + ip
	if !s.limiter.Allow(key, 0.2, 8) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "尝试过于频繁，请稍后再试")
		return
	}
	since := time.Now().Add(-15 * time.Minute)
	if n, _ := s.Store.RecentFailures(r.Context(), ip, req.Username, since); n >= 10 {
		writeError(w, http.StatusTooManyRequests, "locked", "失败次数过多，请 15 分钟后再试")
		return
	}
	fails, _ := s.Store.RecentFailures(r.Context(), ip, req.Username, since)
	always := s.Store.Settings(r.Context())["security.captcha_login"] == "1"
	if always || fails >= 3 {
		if req.CaptchaID == "" || req.CaptchaCode == "" {
			writeError(w, http.StatusBadRequest, "captcha_required", "请输入图形验证码")
			return
		}
		if !s.captcha.Verify(req.CaptchaID, req.CaptchaCode) {
			_ = s.Store.RecordLoginAttempt(r.Context(), ip, req.Username, false)
			writeError(w, http.StatusBadRequest, "captcha_invalid", "图形验证码不正确")
			return
		}
	}
	u, err := s.Store.UserByUsername(r.Context(), req.Username)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			u, err = s.Store.UserByEmail(r.Context(), req.Username)
		}
	}
	localOK := err == nil && u != nil && u.Status == "active" && auth.VerifyPassword(u.PasswordHash, req.Password)
	if !localOK && s.Store.Settings(r.Context())["security.ldap_enabled"] == "1" {
		if lu, lerr := s.tryLDAPLogin(r.Context(), req.Username, req.Password); lerr == nil && lu != nil {
			u, localOK = lu, true
		}
	}
	if !localOK {
		_ = s.Store.RecordLoginAttempt(r.Context(), ip, req.Username, false)
		if fails, _ := s.Store.RecentFailures(r.Context(), ip, req.Username, since); fails == 5 || fails == 10 {
			s.notifyIMAsync(fmt.Sprintf("登录失败告警：%s 自 %s 已连续失败 %d 次", req.Username, ip, fails))
			s.audit(r, "security.login_failed", "user", req.Username, fmt.Sprintf("连续登录失败 %d 次，来源 %s", fails, ip))
		}
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码不正确")
		return
	}
	_ = s.Store.ClearFailures(r.Context(), ip, req.Username)
	if !s.passSecondFactor(w, r, u, req) {
		_ = s.Store.RecordLoginAttempt(r.Context(), ip, req.Username, false)
		return
	}
	if !s.enforceSecondFactorPolicy(w, r, u) {
		_ = s.Store.RecordLoginAttempt(r.Context(), ip, req.Username, false)
		return
	}
	if lastIP := s.Store.LastLoginIP(r.Context(), u.ID); lastIP != "" && lastIP != ip {
		s.notifyIMAsync("新 IP 登录提醒：" + u.Username + " 从 " + ip + " 登录（上次 " + lastIP + "）")
		s.audit(r.WithContext(context.WithValue(r.Context(), ctxUser, u)), "login_new_ip", "user", u.ID, "新 IP 登录："+ip+"（上次 "+lastIP+"）")
	}
	token, sess, err := s.Store.CreateSession(r.Context(), u.ID, ip, r.UserAgent(), SessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_failed", "登录失败，请稍后重试")
		return
	}
	s.redisSessionPut(r.Context(), token, sess, u)
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: int(SessionTTL.Seconds()),
	})
	http.SetCookie(w, &http.Cookie{
		Name: CSRFCookie, Value: sess.CSRF, Path: "/", HttpOnly: false,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: int(SessionTTL.Seconds()),
	})
	_ = s.Store.RecordLoginAttempt(r.Context(), ip, u.Username, true)
	s.Store.TouchLogin(r.Context(), u.ID)
	s.audit(r.WithContext(context.WithValue(r.Context(), ctxUser, u)), "login", "user", u.ID, "登录成功")
	s.attachUserAvatar(r.Context(), u)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":         u,
		"csrf":         sess.CSRF,
		"permissions":  s.permsFor(u),
		"must_onboard": s.Store.Settings(r.Context())["admin.onboarded"] != "1",
	})
}

func (s *Server) apiLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		_ = s.Store.DeleteSession(r.Context(), c.Value)
		s.redisSessionDelete(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: "", Path: "/", MaxAge: -1})
	s.audit(r, "logout", "user", "", "退出登录")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	s.attachUserAvatar(r.Context(), u)
	sess := sessionFrom(r)
	st := s.Store.Settings(r.Context())
	csrf := ""
	if sess != nil {
		csrf = sess.CSRF
	}
	secret, _ := s.Store.UserTOTPSecret(r.Context(), u.ID)
	recovery, _ := s.Store.CountRecoveryCodes(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":           u,
		"csrf":           csrf,
		"permissions":    s.permsFor(u),
		"must_onboard":   st["admin.onboarded"] != "1",
		"version":        s.Version,
		"totp_enabled":   secret != "" && !strings.HasPrefix(secret, "pending:"),
		"recovery_codes": recovery,
		"api_token":      apiTokenFrom(r) != nil,
		"webhook_events": webhookEvents(),
		"site": map[string]string{
			"title":     st["site.title"],
			"tagline":   st["site.tagline"],
			"url":       st["site.url"],
			"installed": st["site.installed"],
		},
	})
}

// --- install page (Go rendered so it works before the SPA is available) ---

var installTmpl = template.Must(template.New("install").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light">
<title>安装 {{.SiteTitle}} · Kernpad</title>
<style>
:root{color-scheme:light;--ink:#19152d;--ink2:#3a3450;--muted:#716b82;--dim:#9b95a8;--line:#e8e1d7;--line2:#dcd4c7;--brand:#5f4bff;--brand2:#8a62ff;--violet:#b06cff;--mono:ui-monospace,"SFMono-Regular",Menlo,Consolas,monospace;--serif:"Noto Serif SC","Songti SC","STSong",Georgia,serif;--sans:"Inter","SF Pro Text","Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}
*{box-sizing:border-box}
html,body{margin:0;min-height:100%}
body{min-height:100vh;display:grid;place-items:center;padding:28px;color:var(--ink);font-family:var(--sans);-webkit-font-smoothing:antialiased;
  background:radial-gradient(1000px 640px at 10% 0%,rgba(116,94,255,.16),transparent 60%),radial-gradient(880px 560px at 96% 100%,rgba(68,208,220,.1),transparent 60%),#ece7df}
body::before{content:"";position:fixed;inset:0;pointer-events:none;opacity:.45;
  background-image:radial-gradient(rgba(28,20,60,.13) .6px,transparent .7px);background-size:22px 22px;
  mask-image:linear-gradient(180deg,rgba(0,0,0,.55),transparent 62%);-webkit-mask-image:linear-gradient(180deg,rgba(0,0,0,.55),transparent 62%)}
.card{position:relative;z-index:1;width:min(920px,100%);display:grid;grid-template-columns:minmax(0,.82fr) minmax(0,1.18fr);overflow:hidden;border-radius:30px;background:#fbf9f5;border:1px solid rgba(255,255,255,.7);box-shadow:0 38px 90px rgba(36,24,72,.2),0 2px 0 rgba(255,255,255,.7) inset}
.story{position:relative;overflow:hidden;padding:36px 32px 30px;color:#f5f2ff;background:radial-gradient(460px 400px at 86% 4%,rgba(128,91,255,.36),transparent 66%),radial-gradient(420px 360px at 0% 98%,rgba(48,197,214,.16),transparent 62%),linear-gradient(165deg,#15102f 0%,#1b1440 46%,#120e28 100%);display:flex;flex-direction:column;gap:22px}
.story::after{content:"";position:absolute;inset:0;pointer-events:none;opacity:.4;background-image:radial-gradient(rgba(255,255,255,.11) .7px,transparent .8px);background-size:20px 20px;mask-image:linear-gradient(180deg,#000,transparent 80%);-webkit-mask-image:linear-gradient(180deg,#000,transparent 80%)}
.brand{position:relative;z-index:1;display:flex;align-items:center;gap:11px;font-weight:700;font-size:19px;letter-spacing:.3px}
.mark{width:42px;height:42px;flex:none;border-radius:13px;display:grid;place-items:center;font-weight:800;font-size:20px;color:#fff;background:linear-gradient(140deg,#6f5bff,#a26bff 60%,#e2a2ff);box-shadow:0 12px 26px rgba(96,70,255,.42),inset 0 1px 0 rgba(255,255,255,.35)}
.story .kicker{position:relative;z-index:1;margin-top:10px;font-size:10px;letter-spacing:.22em;text-transform:uppercase;color:#a99fe0}
.story h1{position:relative;z-index:1;margin:0;font-family:var(--serif);font-weight:600;font-size:33px;line-height:1.38;letter-spacing:.2px;color:#fbf9ff}
.story h1 .grad{background:linear-gradient(100deg,#c9b9ff,#8ee8f2 82%);-webkit-background-clip:text;background-clip:text;color:transparent}
.story p{position:relative;z-index:1;margin:0;color:#b9b2d6;font-size:12.5px;line-height:1.85;max-width:280px}
.orbit{position:relative;z-index:1;flex:1;min-height:150px;display:grid;place-items:center}
.orbit svg{width:190px;height:190px;overflow:visible}
.orbit .ring{fill:none;stroke:rgba(193,181,255,.34);stroke-width:1}
.orbit .ring.thin{stroke:rgba(130,231,240,.4);stroke-dasharray:2 7;stroke-linecap:round}
.orbit .core{filter:drop-shadow(0 10px 24px rgba(128,96,255,.6))}
.story .foot{position:relative;z-index:1;font-size:10.5px;letter-spacing:.08em;color:#8d85b0}
.form-side{padding:38px 40px 34px;display:flex;flex-direction:column;justify-content:center}
.eyebrow{font-size:10px;letter-spacing:.2em;text-transform:uppercase;color:var(--dim);font-weight:700;margin:0 0 8px}
.form-side h2{margin:0 0 8px;font-family:var(--serif);font-weight:600;font-size:27px;line-height:1.3;color:var(--ink)}
p.sub{color:var(--muted);margin:0 0 22px;font-size:13px;line-height:1.75}
label{display:block;font-size:12.5px;font-weight:600;color:var(--ink2);margin:14px 0 7px}
input[type=text],input[type=email],input[type=password]{width:100%;height:46px;padding:0 14px;border:1px solid var(--line2);border-radius:12px;background:#fdfcfa;color:var(--ink);font-size:14px;font-family:inherit;outline:none;transition:border-color .16s,box-shadow .16s,background .16s}
input[type=text]::placeholder,input[type=email]::placeholder,input[type=password]::placeholder{color:#b1abb9}
input[type=text]:hover,input[type=email]:hover,input[type=password]:hover{border-color:#c9c0b0}
input:focus{border-color:#6d59ff;box-shadow:0 0 0 4px rgba(109,89,255,.12);background:#fff}
button{margin-top:22px;width:100%;min-height:50px;border:0;border-radius:14px;background:linear-gradient(135deg,#5642f2 0%,#7358ff 48%,#9f66ff 100%);color:#fff;font-size:14.5px;font-weight:700;letter-spacing:.02em;cursor:pointer;font-family:var(--sans);box-shadow:0 14px 30px rgba(86,66,242,.3),inset 0 1px 0 rgba(255,255,255,.22);transition:transform .12s,filter .15s}
button:hover{transform:translateY(-1px);filter:brightness(1.06)}
button:active{transform:translateY(0)}
button:focus-visible{outline:2px solid #705cff;outline-offset:3px}
.msg{margin:0 0 16px;padding:11px 13px;border-radius:12px;background:#fff1f2;border:1px solid #f2cfd4;color:#a63d4b;font-size:12.5px;line-height:1.6}
.check{display:flex;gap:8px;align-items:center;margin-top:16px;font-size:12.5px;color:#4a4460;font-weight:500;cursor:pointer}
.check input{width:16px;height:16px;accent-color:var(--brand);flex:none}
.tip{font-size:11.5px;color:var(--dim);margin:20px 0 0;line-height:1.8;padding-top:16px;border-top:1px solid #f0ebe2}
.tip code{font-family:var(--mono);font-size:10.5px;color:#5f4bff}
@media(max-width:820px){
  body{padding:14px}
  .card{grid-template-columns:1fr;border-radius:24px}
  .story{padding:24px 22px 22px;gap:14px}
  .story .kicker{margin-top:0}
  .story h1{font-size:26px}
  .story h1 br{display:none}
  .story p{max-width:520px;font-size:12px}
  .orbit{display:none}
  .story .foot{display:none}
  .form-side{padding:24px 22px 24px}
  .form-side h2{font-size:23px}
}
@media(prefers-reduced-motion:reduce){*{transition:none!important;animation:none!important}}
</style></head><body>
<main class="card">
  <aside class="story">
    <div class="brand"><span class="mark" aria-hidden="true">K</span> Kernpad</div>
    <span class="kicker">Welcome home</span>
    <h1>写下第一行字，<br>让它们<span class="grad">从此生长</span>。</h1>
    <p>一个安静、克制、属于你自己的内容之家。只需一分钟，完成站点初始化。</p>
    <div class="orbit" aria-hidden="true">
      <svg viewBox="0 0 320 320">
        <defs>
          <linearGradient id="ringGrad" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#9d86ff"/><stop offset=".55" stop-color="#61d7e3"/><stop offset="1" stop-color="#d18bff"/></linearGradient>
          <radialGradient id="coreGrad" cx="35%" cy="28%" r="80%"><stop offset="0" stop-color="#c7b8ff"/><stop offset=".45" stop-color="#775bff"/><stop offset="1" stop-color="#3326a8"/></radialGradient>
        </defs>
        <circle class="ring" cx="160" cy="160" r="126"/>
        <circle class="ring thin" cx="160" cy="160" r="96"/>
        <circle class="ring" cx="160" cy="160" r="68"/>
        <path d="M160 34a126 126 0 0 1 116 77" fill="none" stroke="url(#ringGrad)" stroke-width="2.4" stroke-linecap="round"/>
        <circle cx="160" cy="34" r="5" fill="#fff"/>
        <circle cx="242" cy="218" r="4" fill="#fff" opacity=".85"/>
        <circle cx="90" cy="136" r="3.5" fill="#fff" opacity=".65"/>
        <rect class="core" x="132" y="132" width="56" height="56" rx="17" fill="url(#coreGrad)" stroke="rgba(255,255,255,.35)" stroke-width="1.5"/>
        <path d="M150 149v22M170 149 153 160l18 11" fill="none" stroke="#fff" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round" opacity=".95"/>
      </svg>
    </div>
    <span class="foot">Single binary · SQLite / MySQL / PostgreSQL</span>
  </aside>
  <section class="form-side">
    <p class="eyebrow">First launch</p>
    <h2>创建你的管理员账号</h2>
    <p class="sub">第一次启动，先创建你的管理员账号。</p>
    {{if .Error}}<div class="msg" role="alert">{{.Error}}</div>{{end}}
    <form method="post" action="/install">
      <input type="hidden" name="csrf" value="{{.CSRF}}">
      <label for="site_title">站点名称</label>
      <input id="site_title" type="text" name="site_title" value="{{.SiteTitle}}" placeholder="例如：我的写作空间" required>
      <label for="username">管理员用户名</label>
      <input id="username" type="text" name="username" value="{{.Username}}" placeholder="3-32 位字母或数字" required>
      <label for="email">邮箱（可选）</label>
      <input id="email" type="email" name="email" value="{{.Email}}" placeholder="you@example.com">
      <label for="password">密码</label>
      <input id="password" type="password" name="password" placeholder="至少 8 位" required minlength="8">
      <label class="check"><input type="checkbox" name="sample" value="1" checked> 载入示例文章与页面</label>
      <button type="submit">创建站点</button>
    </form>
    <p class="tip">安装完成后，后台入口在页面右上角的用户图标，也可以直接访问 <code>/admin</code>。<br>Kernpad 所有数据都在一个 SQLite 文件里，备份只需复制该文件。</p>
  </section>
</main></body></html>`))

type installPageData struct {
	SiteTitle, Username, Email, CSRF, Error string
}

func csrfTokenFromCtx(r *http.Request) string {
	if v, ok := r.Context().Value(csrfCookieCtx).(string); ok && v != "" {
		return v
	}
	if c, err := r.Cookie(CSRFCookie); err == nil {
		return c.Value
	}
	return ""
}

func (s *Server) handleInstallPage(w http.ResponseWriter, r *http.Request) {
	if s.Store.Settings(r.Context())["site.installed"] == "1" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	token := csrfTokenFromCtx(r)
	if token == "" {
		token = randomHex(20)
		http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: token, Path: "/", HttpOnly: false,
			SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: 60 * 60 * 24 * 30})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = installTmpl.Execute(w, installPageData{SiteTitle: "Kernpad", CSRF: token})
}

func (s *Server) handleInstallSubmit(w http.ResponseWriter, r *http.Request) {
	if s.Store.Settings(r.Context())["site.installed"] == "1" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "请求格式不正确", http.StatusBadRequest)
		return
	}
	err := s.install(r.Context(), r.FormValue("site_title"), r.FormValue("username"), r.FormValue("email"),
		r.FormValue("password"), r.FormValue("sample") == "1")
	if err != nil {
		token := ""
		if c, cerr := r.Cookie(CSRFCookie); cerr == nil {
			token = c.Value
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = installTmpl.Execute(w, installPageData{
			SiteTitle: r.FormValue("site_title"), Username: r.FormValue("username"),
			Email: r.FormValue("email"), CSRF: token, Error: err.Error(),
		})
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

var _ = sql.ErrNoRows
