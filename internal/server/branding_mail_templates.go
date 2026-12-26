package server

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"strings"

	"kernpad/internal/mailer"
)

// Login branding is public so the admin login page can be styled before auth.
func (s *Server) apiLoginBranding(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"site_title": pickText(st["site.title"], "Kernpad"),
		"title":      st["appearance.login_title"],
		"subtitle":   st["appearance.login_subtitle"],
		"logo":       st["appearance.login_logo"],
		"bg":         st["appearance.login_bg"],
		"footer":     st["appearance.login_footer"],
		"accent":     st["appearance.login_accent"],
		"site_logo":  st["site.logo"],
	})
}

var mailTemplateDefaults = map[string]string{
	"comment.subject":    "【{{site}}】有新的评论待审核",
	"comment.html":       `<p>文章：{{title}}</p><p>访客：{{author}}</p><p>{{body}}</p><p><a href="{{link}}">前往审核</a></p>`,
	"review.subject":     "【{{site}}】内容待审核：{{title}}",
	"review.html":        `<p>作者：{{author}}</p><p>内容：{{title}}</p><p>备注：{{note}}</p><p><a href="{{link}}">前往审核队列</a></p>`,
	"rejected.subject":   "【{{site}}】内容被驳回：{{title}}",
	"rejected.html":      `<p>你的内容《{{title}}》被驳回。</p><p>原因：{{note}}</p><p><a href="{{link}}">修改并重新提交</a></p>`,
	"reply.subject":      "【{{site}}】{{author}} 回复了你的评论",
	"reply.html":         `<p>{{author}} 回复了你在《{{title}}》下的评论：</p><p>{{body}}</p><p><a href="{{link}}">查看回复</a></p>`,
	"approved.subject":   "【{{site}}】你的评论已通过审核",
	"approved.html":      `<p>你在《{{title}}》下的评论已公开：</p><p>{{body}}</p><p><a href="{{link}}">查看文章</a></p>`,
	"magic.subject":      "【{{site}}】登录链接",
	"magic.html":         `<p>点击下面的链接登录（15 分钟内有效）：</p><p><a href="{{link}}">{{link}}</a></p><p>如果不是你本人操作，请忽略本邮件。</p>`,
	"verify.subject":     "【{{site}}】请验证你的邮箱",
	"verify.html":        `<p>欢迎注册 {{site}}！请点击下方链接验证邮箱（24 小时内有效）：</p><p><a href="{{link}}">{{link}}</a></p>`,
	"newsletter.subject": "【{{site}}】请确认订阅",
	"newsletter.html":    `<p>点击下方链接确认订阅 {{site}} 的邮件：</p><p><a href="{{link}}">{{link}}</a></p>`,
	"form.subject":       "【{{site}}】收到新表单：{{title}}",
	"form.html":          `<p>表单内容：</p><pre>{{body}}</pre>`,
	"password.subject":   "【{{site}}】重置密码",
	"password.html":      `<p>点击下方链接重置你的密码（30 分钟内有效）：</p><p><a href="{{link}}">{{link}}</a></p>`,
}

func (s *Server) loadMailTemplates(ctx context.Context) map[string]string {
	out := map[string]string{}
	for k, v := range mailTemplateDefaults {
		out[k] = v
	}
	var saved map[string]string
	if err := json.Unmarshal([]byte(s.Store.Settings(ctx)["mail.templates"]), &saved); err == nil {
		for k, v := range saved {
			if strings.TrimSpace(v) != "" {
				out[k] = v
			}
		}
	}
	return out
}

func (s *Server) apiMailTemplatesGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"templates": s.loadMailTemplates(r.Context()),
		"defaults":  mailTemplateDefaults,
	})
}

func (s *Server) apiMailTemplatesPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Templates map[string]string `json:"templates"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	clean := map[string]string{}
	total := 0
	for k, v := range req.Templates {
		if _, ok := mailTemplateDefaults[k]; !ok {
			continue
		}
		if len(v) > 32<<10 {
			writeError(w, http.StatusBadRequest, "too_large", "模板内容过大")
			return
		}
		total += len(v)
		clean[k] = v
	}
	if total > 128<<10 {
		writeError(w, http.StatusBadRequest, "too_large", "模板总大小超出限制")
		return
	}
	raw, _ := json.Marshal(clean)
	if err := s.Store.SetSettings(r.Context(), map[string]string{"mail.templates": string(raw)}); err != nil {
		writeError(w, http.StatusInternalServerError, "save_failed", err.Error())
		return
	}
	s.audit(r, "mail.templates_save", "settings", "", "保存邮件模板")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// applyMailTpl overrides subject/html with admin templates when configured.
func (s *Server) applyMailTpl(ctx context.Context, kind string, msg mailer.Message, data map[string]string) mailer.Message {
	tpl := s.loadMailTemplates(ctx)
	subjectTpl := strings.TrimSpace(tpl[kind+".subject"])
	htmlTpl := strings.TrimSpace(tpl[kind+".html"])
	if subjectTpl == "" && htmlTpl == "" {
		return msg
	}
	fill := func(t string, escape bool) string {
		for k, v := range data {
			if escape {
				v = html.EscapeString(v)
			}
			t = strings.ReplaceAll(t, "{{"+k+"}}", v)
		}
		return t
	}
	if subjectTpl != "" {
		msg.Subject = fill(subjectTpl, false)
	}
	if htmlTpl != "" {
		msg.HTML = fill(htmlTpl, true)
	}
	return msg
}
