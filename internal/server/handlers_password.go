package server

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/mailer"
	"kernpad/internal/store"
)

// apiForgotPassword always answers with the same generic message so the
// endpoint cannot be used to enumerate accounts.
func (s *Server) apiForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	ip := clientIP(r)
	if !s.limiter.Allow("forgot:"+ip, 0.05, 3) {
		writeJSON(w, http.StatusOK, map[string]string{"message": "如果该邮箱已注册，重置链接会发送到邮箱"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	generic := map[string]string{"message": "如果该邮箱已注册，重置链接会发送到邮箱"}
	if email == "" {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	u, err := s.Store.UserByEmail(r.Context(), email)
	if err != nil || u.Status != "active" {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	token, err := s.Store.CreatePasswordReset(r.Context(), u.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	cfg := mailer.FromSettings(s.Store.Settings(r.Context()))
	link := s.siteBase(r) + "/reset?token=" + token
	body := fmt.Sprintf("你好 %s：\n\n有人为你的 Kernpad 账号申请了密码重置。\n如果这是你本人操作，请打开下面的链接设置新密码（30 分钟内有效）：\n\n%s\n\n如果不是你本人操作，可以忽略这封邮件，密码不会改变。\n\nKernpad · 用写作对抗遗忘", u.Name(), link)
	if !cfg.Ready() {
		s.Logger.Warn("password reset requested but mail is not configured", "user", u.ID)
		writeJSON(w, http.StatusOK, generic)
		return
	}
	go func() {
		if err := s.sendMail(context.Background(), u.Email, mailer.Message{Subject: "重置 Kernpad 密码", Text: body}); err != nil {
			s.Logger.Warn("password reset mail failed", "user", u.ID, "err", err)
		}
	}()
	writeJSON(w, http.StatusOK, generic)
}

var resetTmpl = template.Must(template.New("reset").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>重置密码 · {{.Site}}</title>
<style>
:root{--primary:#4f46e5;--ink:#1e1b4b;--muted:#6b7280;--bg:#f9fafe;--line:#e5e7f2}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:radial-gradient(900px 500px at 15% -10%,#ede9fe 0%,transparent 60%),var(--bg);font-family:system-ui,-apple-system,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;color:var(--ink);padding:24px}
.card{width:100%;max-width:420px;background:#fff;border:1px solid var(--line);border-radius:20px;padding:32px;box-shadow:0 24px 60px -32px rgba(30,27,75,.35)}
.logo{display:flex;align-items:center;gap:10px;margin-bottom:22px}
.logo b{width:36px;height:36px;border-radius:10px;background:linear-gradient(135deg,#6366f1,#a855f7);display:grid;place-items:center;color:#fff;font-size:18px}
h1{font-size:22px;margin:0 0 8px}
p.sub{color:var(--muted);font-size:14px;margin:0 0 22px;line-height:1.6}
label{display:block;font-size:13px;font-weight:600;margin:14px 0 6px}
input{width:100%;height:44px;border:1px solid var(--line);border-radius:10px;padding:0 12px;font-size:15px;background:#fbfbfe}
input:focus{outline:none;border-color:var(--primary);box-shadow:0 0 0 3px rgba(79,70,229,.12)}
button{width:100%;height:46px;margin-top:22px;border:0;border-radius:10px;background:var(--primary);color:#fff;font-size:15px;font-weight:600;cursor:pointer}
button:hover{background:#4338ca}
.err{color:#dc2626;font-size:13px;margin-top:12px;min-height:18px}
.ok{color:#059669;font-size:14px;line-height:1.7}
a{color:var(--primary);text-decoration:none;font-size:13px}
.foot{margin-top:18px;text-align:center;color:var(--muted);font-size:12px}
</style></head><body>
<div class="card">
  <div class="logo"><b>K</b><strong>{{.Site}}</strong></div>
  <h1>设置新密码</h1>
  {{if .Done}}
    <p class="ok">密码已更新，旧会话已全部退出。<br>现在可以用新密码登录后台。</p>
    <p style="margin-top:20px"><a href="/admin/login">前往登录 →</a></p>
  {{else}}
    <p class="sub">请输入新密码（至少 8 位）。设置成功后，所有已登录设备都需要重新登录。</p>
    <form method="post" action="/reset">
      <input type="hidden" name="token" value="{{.Token}}">
      <label for="p1">新密码</label>
      <input id="p1" name="password" type="password" minlength="8" required autocomplete="new-password">
      <label for="p2">确认新密码</label>
      <input id="p2" name="password2" type="password" minlength="8" required autocomplete="new-password">
      <div class="err">{{.Error}}</div>
      <button type="submit">保存新密码</button>
    </form>
  {{end}}
  <div class="foot">{{.Foot}}</div>
</div>
</body></html>`))

type resetPageData struct {
	Site  string
	Foot  string
	Token string
	Error string
	Done  bool
}

func (s *Server) resetPageData(r *http.Request) resetPageData {
	st := s.Store.Settings(r.Context())
	site := st["site.title"]
	if site == "" {
		site = "Kernpad"
	}
	return resetPageData{Site: site, Foot: "Kernpad · 用写作对抗遗忘", Token: r.URL.Query().Get("token")}
}

func (s *Server) handleResetPage(w http.ResponseWriter, r *http.Request) {
	data := s.resetPageData(r)
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		if data.Token == "" {
			data.Error = "链接缺少参数，请从邮件中重新打开重置链接。"
		}
		_ = resetTmpl.Execute(w, data)
		return
	}
	if err := r.ParseForm(); err != nil {
		data.Error = "表单格式不正确"
		_ = resetTmpl.Execute(w, data)
		return
	}
	data.Token = strings.TrimSpace(r.FormValue("token"))
	password := r.FormValue("password")
	confirm := r.FormValue("password2")
	if data.Token == "" {
		data.Error = "链接已失效，请重新申请重置邮件。"
		_ = resetTmpl.Execute(w, data)
		return
	}
	if len(password) < 8 {
		data.Error = "密码至少 8 位"
		_ = resetTmpl.Execute(w, data)
		return
	}
	if password != confirm {
		data.Error = "两次输入的密码不一致"
		_ = resetTmpl.Execute(w, data)
		return
	}
	userID, err := s.Store.ConsumePasswordReset(r.Context(), data.Token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			data.Error = "链接已过期或已被使用，请重新申请。"
		} else {
			data.Error = "重置失败，请稍后再试。"
		}
		_ = resetTmpl.Execute(w, data)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		data.Error = "密码不符合要求"
		_ = resetTmpl.Execute(w, data)
		return
	}
	if err := s.Store.UpdatePassword(r.Context(), userID, hash); err != nil {
		data.Error = "保存失败，请稍后再试。"
		_ = resetTmpl.Execute(w, data)
		return
	}
	_ = s.Store.DeleteUserSessions(r.Context(), userID)
	s.Logger.Info("password reset completed", "user", userID, "at", time.Now().UTC())
	data.Done = true
	_ = resetTmpl.Execute(w, data)
}
