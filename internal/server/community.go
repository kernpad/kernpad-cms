package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/mailer"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

const ReaderCookie = "kp_reader"

func (s *Server) normalizeSender() {}

// normalizeAccess canonicalises the access field on content.
func normalizeAccess(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "members", "member", "private":
		return "members"
	default:
		return ""
	}
}

// meiliSyncAsync pushes content updates to a configured Meilisearch instance.
func (s *Server) meiliSyncAsync(c *model.Content) {
	s.meiliSyncContentAsync(c)
}

func (s *Server) readerFrom(r *http.Request) *model.Reader {
	c, err := r.Cookie(ReaderCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	rd, err := s.Store.ReaderBySession(r.Context(), store.HashToken(c.Value))
	if err != nil {
		return nil
	}
	return rd
}

func (s *Server) setReaderCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: ReaderCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: 60 * 60 * 24 * 30})
}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// communityPublicRoutes registers public reader, newsletter, form, webmention and OAuth routes.
func (s *Server) communityPublicRoutes(api chi.Router) {
	api.Post("/reader/register", s.apiReaderRegister)
	api.Post("/reader/login", s.apiReaderLogin)
	api.Post("/reader/logout", s.apiReaderLogout)
	api.Get("/reader/me", s.apiReaderMe)
	api.Post("/reader/magic", s.apiReaderMagic)
	api.Get("/reader/magic/verify", s.apiReaderMagicVerify)
	api.Post("/newsletter/subscribe", s.apiNewsletterSubscribe)
	api.Get("/newsletter/confirm", s.apiNewsletterConfirm)
	api.Post("/newsletter/unsubscribe", s.apiNewsletterUnsubscribe)
	api.Get("/forms/{slug}", s.apiFormGet)
	api.Post("/forms/{slug}/submit", s.apiFormSubmit)
	api.Post("/webmention", s.apiWebmentionReceive)
	api.Get("/oauth/{provider}/start", s.apiOAuthStart)
	api.Get("/oauth/{provider}/callback", s.apiOAuthCallback)
}

// communityAdminRoutes registers admin-only reader, newsletter, form, webmention and OAuth routes.
func (s *Server) communityAdminRoutes(priv chi.Router) {
	priv.Get("/readers", s.apiReaderList)
	priv.Put("/readers/{id}", s.apiReaderUpdate)
	priv.With(s.RequirePerm(auth.PermUserManage)).Post("/readers/batch", s.apiReaderBatch)
	priv.With(s.RequirePerm(auth.PermUserManage)).Get("/readers/export", s.apiReaderExportCSV)

	priv.Get("/content-types", s.apiContentTypeList)
	priv.Post("/content-types", s.apiContentTypeSave)
	priv.Delete("/content-types/{id}", s.apiContentTypeDelete)

	priv.Get("/forms", s.apiFormList)
	priv.Post("/forms", s.apiFormSave)
	priv.Delete("/forms/{id}", s.apiFormDelete)
	priv.Get("/forms/{id}/submissions", s.apiFormSubmissions)

	priv.Get("/newsletter", s.apiNewsletterList)
	priv.Post("/newsletter/broadcast", s.apiNewsletterBroadcast)

	priv.Get("/webmentions", s.apiWebmentionList)
	priv.Post("/webmentions/{id}/status", s.apiWebmentionStatus)
	priv.Post("/webmentions/send", s.apiWebmentionSend)

	priv.Get("/content/{id}/lock", s.apiLockGet)
	priv.Post("/content/{id}/lock", s.apiLockAcquire)
	priv.Delete("/content/{id}/lock", s.apiLockRelease)
	priv.Get("/content/{id}/lock/events", s.apiLockEvents)

	priv.Post("/ops/static-export", s.apiStaticExport)
}

func (s *Server) apiReaderRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email, Name, Password string
		CaptchaID             string `json:"captcha_id"`
		Captcha               string `json:"captcha"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || !strings.Contains(req.Email, "@") {
		writeError(w, http.StatusBadRequest, "invalid_email", "邮箱格式不正确")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, http.StatusBadRequest, "weak_password", "密码至少 6 位")
		return
	}
	st := s.Store.Settings(r.Context())
	if st["readers.enabled"] == "0" {
		writeError(w, http.StatusForbidden, "readers_disabled", "读者账号功能未开启")
		return
	}
	if s.limiter != nil && !s.limiter.Allow("register:"+clientIP(r), 0.0167, 5) {
		writeError(w, http.StatusTooManyRequests, "too_many_requests", "注册过于频繁，请稍后再试")
		return
	}
	if st["readers.captcha"] != "0" && !s.captcha.Verify(req.CaptchaID, req.Captcha) {
		writeError(w, http.StatusBadRequest, "captcha_invalid", "验证码不正确或已过期")
		return
	}
	if _, err := s.Store.ReaderByEmail(r.Context(), req.Email); err == nil {
		writeError(w, http.StatusConflict, "email_exists", "该邮箱已注册")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		storeErr(w, err)
		return
	}
	rd, err := s.Store.CreateReader(r.Context(), req.Email, strings.TrimSpace(req.Name), hash)
	if err != nil {
		storeErr(w, err)
		return
	}
	cfg := mailer.FromSettings(st)
	verifyRequired := st["readers.verify_email"] == "1" && cfg.Ready()
	if verifyRequired {
		token := randomToken(24)
		if err := s.Store.CreateMagicLink(r.Context(), req.Email, store.HashToken(token), 24*time.Hour); err == nil {
			link := strings.TrimRight(s.baseURLFor(r.Context()), "/") + "/api/v1/reader/magic/verify?token=" + url.QueryEscape(token)
			site := pickText(st["site.title"], "Kernpad")
			msg := s.applyMailTpl(r.Context(), "verify", mailer.Message{
				Subject: "请验证你的邮箱",
				Text:    "欢迎注册 " + site + "！请点击下面的链接验证邮箱（24 小时内有效）：\n\n" + link,
			}, map[string]string{"site": site, "link": link, "email": req.Email})
			_ = s.sendMail(r.Context(), req.Email, msg)
		}
		writeJSON(w, http.StatusCreated, map[string]any{"reader": rd, "verification_required": true, "message": "验证邮件已发送，请查收并点击链接完成验证"})
		return
	}
	_ = s.Store.MarkReaderVerified(r.Context(), rd.ID)
	rd.EmailVerified = true
	token := randomToken(24)
	_ = s.Store.CreateReaderSession(r.Context(), store.HashToken(token), rd.ID, 30*24*time.Hour)
	s.setReaderCookie(w, token)
	writeJSON(w, http.StatusCreated, map[string]any{"reader": rd})
}

func (s *Server) apiReaderLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{ Email, Password string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	rd, err := s.Store.ReaderByEmail(r.Context(), req.Email)
	if err != nil || !auth.VerifyPassword(rd.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "邮箱或密码不正确")
		return
	}
	if rd.Status != "active" {
		writeError(w, http.StatusForbidden, "disabled", "账号已停用")
		return
	}
	st := s.Store.Settings(r.Context())
	if st["readers.verify_email"] == "1" && mailer.FromSettings(st).Ready() && !rd.EmailVerified {
		writeError(w, http.StatusForbidden, "email_unverified", "请先验证邮箱后再登录；若未收到邮件，可重新发送验证邮件")
		return
	}
	token := randomToken(24)
	_ = s.Store.CreateReaderSession(r.Context(), store.HashToken(token), rd.ID, 30*24*time.Hour)
	s.setReaderCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{"reader": rd})
}

func (s *Server) apiReaderLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(ReaderCookie); err == nil && c.Value != "" {
		_ = s.Store.DeleteReaderSession(r.Context(), store.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: ReaderCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiReaderMe(w http.ResponseWriter, r *http.Request) {
	rd := s.readerFrom(r)
	if rd == nil {
		writeJSON(w, http.StatusOK, map[string]any{"reader": nil, "is_member": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reader": rd, "is_member": rd.IsMember()})
}

func (s *Server) apiReaderMagic(w http.ResponseWriter, r *http.Request) {
	var req struct{ Email string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "invalid_email", "邮箱格式不正确")
		return
	}
	token := randomToken(24)
	if err := s.Store.CreateMagicLink(r.Context(), email, store.HashToken(token), 15*time.Minute); err != nil {
		storeErr(w, err)
		return
	}
	link := strings.TrimRight(s.baseURLFor(r.Context()), "/") + "/api/v1/reader/magic/verify?token=" + url.QueryEscape(token)
	st := s.Store.Settings(r.Context())
	cfg := mailer.FromSettings(st)
	if cfg.Ready() {
		site := pickText(st["site.title"], "Kernpad")
		msg := s.applyMailTpl(r.Context(), "magic", mailer.Message{
			Subject: "Kernpad 登录链接",
			Text:    "点击下面的链接登录（15 分钟内有效）：\n\n" + link + "\n\n如果不是你本人操作，请忽略本邮件。",
		}, map[string]string{"site": site, "link": link, "email": email})
		_ = s.sendMail(r.Context(), email, msg)
	} else {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "link": link, "note": "SMTP 未配置，链接已直接返回"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiReaderMagicVerify(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeError(w, http.StatusBadRequest, "missing_token", "缺少令牌")
		return
	}
	email, err := s.Store.ConsumeMagicLink(r.Context(), store.HashToken(token))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_token", "链接无效或已过期")
		return
	}
	email = strings.ToLower(strings.TrimSpace(email))
	rd, err := s.Store.ReaderByEmail(r.Context(), email)
	if err != nil {
		rd, err = s.Store.CreateReader(r.Context(), email, "", "")
		if err != nil {
			storeErr(w, err)
			return
		}
	}
	if rd.Status != "active" {
		writeError(w, http.StatusForbidden, "disabled", "账号已停用")
		return
	}
	if !rd.EmailVerified {
		_ = s.Store.MarkReaderVerified(r.Context(), rd.ID)
		rd.EmailVerified = true
	}
	t := randomToken(24)
	_ = s.Store.CreateReaderSession(r.Context(), store.HashToken(t), rd.ID, 30*24*time.Hour)
	s.setReaderCookie(w, t)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) apiReaderList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListReaders(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiReaderUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Plan    string `json:"plan"`
		Status  string `json:"status"`
		Expires string `json:"plan_expires_at"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id := chi.URLParam(r, "id")
	rd, err := s.Store.ReaderByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	plan := req.Plan
	if plan == "" {
		plan = rd.Plan
	}
	if plan != "free" && plan != "member" {
		writeError(w, http.StatusBadRequest, "invalid_plan", "套餐只能是 free 或 member")
		return
	}
	var exp *time.Time
	if req.Expires != "" {
		if t, err := time.Parse(time.RFC3339, req.Expires); err == nil {
			exp = &t
		}
	}
	if err := s.Store.SetReaderPlan(r.Context(), id, plan, exp); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiNewsletterSubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct{ Email string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeError(w, http.StatusBadRequest, "invalid_email", "邮箱格式不正确")
		return
	}
	token := randomToken(20)
	sub, err := s.Store.SubscribeNewsletter(r.Context(), email, token)
	if err != nil {
		storeErr(w, err)
		return
	}
	base := strings.TrimRight(s.siteBase(r), "/")
	link := base + "/api/v1/newsletter/confirm?token=" + url.QueryEscape(token)
	st := s.Store.Settings(r.Context())
	cfg := mailer.FromSettings(st)
	if cfg.Ready() {
		site := pickText(st["site.title"], "Kernpad")
		msg := s.applyMailTpl(r.Context(), "newsletter", mailer.Message{
			Subject: "请确认订阅 Kernpad",
			Text:    "点击下面的链接确认订阅：\n\n" + link,
		}, map[string]string{"site": site, "link": link, "email": email})
		_ = s.sendMail(r.Context(), email, msg)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": sub.Status})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": sub.Status, "confirm_url": link, "note": "SMTP 未配置，确认链接已直接返回"})
}

func (s *Server) apiNewsletterConfirm(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.ConfirmNewsletter(r.Context(), r.URL.Query().Get("token")); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_token", "链接无效或已过期")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>订阅已确认</title><body style="font-family:system-ui;padding:48px;text-align:center"><h1>订阅已确认</h1><p>感谢订阅，我们会把新文章发到你的邮箱。</p></body>`))
}

func (s *Server) apiNewsletterUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct{ Token, Email string }
	_ = decodeJSON(r, &req)
	tok := req.Token
	if tok == "" {
		tok = r.URL.Query().Get("token")
	}
	if tok != "" {
		_ = s.Store.UnsubscribeNewsletter(r.Context(), tok)
	} else if req.Email != "" {
		if sub, err := s.Store.NewsletterByEmail(r.Context(), req.Email); err == nil {
			_ = s.Store.UnsubscribeNewsletter(r.Context(), sub.Token)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiNewsletterList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListNewsletter(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiNewsletterBroadcast(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Subject     string `json:"subject"`
		Content     string `json:"content"`
		Segment     string `json:"segment"`
		ScheduledAt string `json:"scheduled_at"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if strings.TrimSpace(req.Subject) == "" || strings.TrimSpace(req.Content) == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "标题和内容不能为空")
		return
	}
	segment := strings.TrimSpace(req.Segment)
	if segment == "" {
		segment = "all"
	}
	if segment != "all" && segment != "member" && segment != "free" {
		writeError(w, http.StatusBadRequest, "bad_segment", "segment 只能是 all / member / free")
		return
	}
	if strings.TrimSpace(req.ScheduledAt) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(req.ScheduledAt))
		if err != nil || !t.After(time.Now()) {
			writeError(w, http.StatusBadRequest, "bad_schedule", "定时时间必须是未来的 RFC3339 时间")
			return
		}
		job, err := s.Store.CreateJob(r.Context(), "newsletter.broadcast",
			map[string]any{"subject": req.Subject, "content": req.Content, "segment": segment}, t)
		if err != nil {
			storeErr(w, err)
			return
		}
		s.audit(r, "newsletter.broadcast.scheduled", "newsletter", job.ID, "定时群发 "+t.Format(time.RFC3339)+" 分段 "+segment)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": true, "id": job.ID, "run_at": t.Format(time.RFC3339), "segment": segment})
		return
	}
	cfg := mailer.FromSettings(s.Store.Settings(r.Context()))
	if !cfg.Enabled {
		writeError(w, http.StatusBadRequest, "smtp_disabled", "SMTP 未配置，无法群发")
		return
	}
	sent, total, err := s.broadcastNewsletter(r.Context(), req.Subject, req.Content, segment)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "broadcast_failed", err.Error())
		return
	}
	s.audit(r, "newsletter.broadcast", "newsletter", "", fmt.Sprintf("群发 %d/%d 分段 %s", sent, total, segment))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sent": sent, "total": total, "segment": segment})
}

// ---- content types ----

func (s *Server) apiContentTypeList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListContentTypes(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiContentTypeSave(w http.ResponseWriter, r *http.Request) {
	var ct model.ContentType
	if err := decodeJSON(r, &ct); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	ct.Slug = strings.TrimSpace(ct.Slug)
	ct.Name = strings.TrimSpace(ct.Name)
	if ct.Slug == "" || ct.Name == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "标识和名称不能为空")
		return
	}
	if len(ct.Fields) == 0 {
		ct.Fields = json.RawMessage("[]")
	}
	var fields []map[string]any
	if err := json.Unmarshal(ct.Fields, &fields); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_fields", "字段定义必须是 JSON 数组")
		return
	}
	if err := s.Store.SaveContentType(r.Context(), &ct); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": ct})
}

func (s *Server) apiContentTypeDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteContentType(r.Context(), chi.URLParam(r, "id")); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- forms ----

func (s *Server) apiFormList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListForms(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiFormGet(w http.ResponseWriter, r *http.Request) {
	f, err := s.Store.FormBySlug(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if !f.Enabled {
		writeError(w, http.StatusNotFound, "not_found", "表单不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"form": map[string]any{"id": f.ID, "slug": f.Slug, "name": f.Name, "fields": f.Fields, "success_text": f.SuccessText}})
}

func (s *Server) apiFormSave(w http.ResponseWriter, r *http.Request) {
	var f model.Form
	if err := decodeJSON(r, &f); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	f.Slug = strings.TrimSpace(f.Slug)
	f.Name = strings.TrimSpace(f.Name)
	if f.Slug == "" || f.Name == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "标识和名称不能为空")
		return
	}
	if len(f.Fields) == 0 {
		f.Fields = json.RawMessage("[]")
	}
	if err := s.Store.SaveForm(r.Context(), &f); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": f})
}

func (s *Server) apiFormDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteForm(r.Context(), chi.URLParam(r, "id")); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiFormSubmit(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	f, err := s.Store.FormBySlug(r.Context(), slug)
	if err != nil || !f.Enabled {
		writeError(w, http.StatusNotFound, "not_found", "表单不存在")
		return
	}
	var data map[string]any
	if err := decodeJSON(r, &data); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	settings := s.Store.Settings(r.Context())
	if settings["forms.captcha"] != "0" {
		id, _ := data["captcha_id"].(string)
		ans, _ := data["captcha_answer"].(string)
		delete(data, "captcha_id")
		delete(data, "captcha_answer")
		if !s.captcha.Verify(id, ans) {
			writeError(w, http.StatusBadRequest, "captcha_invalid", "验证码不正确或已过期")
			return
		}
	}
	ip := r.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 {
		ip = ip[:i]
	}
	if s.limiter != nil && !s.limiter.Allow("form:"+ip, 0.2, 5) {
		writeError(w, http.StatusTooManyRequests, "too_many_requests", "提交过于频繁，请稍后再试")
		return
	}
	var fields []model.FieldDef
	_ = json.Unmarshal(f.Fields, &fields)
	for _, fld := range fields {
		if fld.Required {
			v, ok := data[fld.Key]
			if !ok || strings.TrimSpace(fmt.Sprint(v)) == "" {
				writeError(w, http.StatusBadRequest, "missing_field", "请填写 "+fld.Label)
				return
			}
		}
	}
	raw, _ := json.Marshal(data)
	sub := &model.FormSubmission{FormID: f.ID, Data: raw, IP: r.RemoteAddr, UserAgent: r.UserAgent()}
	if err := s.Store.SubmitForm(r.Context(), sub); err != nil {
		storeErr(w, err)
		return
	}
	if f.NotifyEmail != "" {
		st := s.Store.Settings(r.Context())
		cfg := mailer.FromSettings(st)
		if cfg.Ready() {
			site := pickText(st["site.title"], "Kernpad")
			msg := s.applyMailTpl(r.Context(), "form", mailer.Message{
				Subject: "收到新表单： " + f.Name,
				Text:    string(raw),
			}, map[string]string{"site": site, "title": f.Name, "body": string(raw)})
			_ = s.sendMail(r.Context(), f.NotifyEmail, msg)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "success_text": f.SuccessText})
}

func (s *Server) apiFormSubmissions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListFormSubmissions(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// ---- webmention ----

func (s *Server) apiWebmentionReceive(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	source := strings.TrimSpace(r.FormValue("source"))
	target := strings.TrimSpace(r.FormValue("target"))
	if source == "" || target == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "source 和 target 不能为空")
		return
	}
	su, err := url.Parse(source)
	if err != nil || (su.Scheme != "http" && su.Scheme != "https") {
		writeError(w, http.StatusBadRequest, "invalid_source", "source 不是合法 URL")
		return
	}
	// fetch source and verify it links to target
	cl := &http.Client{Timeout: 6 * time.Second}
	resp, err := cl.Get(source)
	if err != nil {
		writeError(w, http.StatusBadRequest, "source_unreachable", "无法访问 source")
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if !bytes.Contains(body, []byte(target)) {
		writeError(w, http.StatusBadRequest, "no_link", "source 中没有指向 target 的链接")
		return
	}
	cid := ""
	if i := strings.LastIndex(target, "/"); i >= 0 && i+1 < len(target) {
		if c, err := s.Store.ContentBySlug(r.Context(), "post", target[i+1:]); err == nil {
			cid = c.ID
		}
	}
	excerpt := string(body)
	if len(excerpt) > 300 {
		excerpt = excerpt[:300]
	}
	wm := &model.Webmention{Source: source, Target: target, ContentID: cid, Excerpt: excerpt, Status: "pending"}
	if err := s.Store.CreateWebmention(r.Context(), wm); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) apiWebmentionList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListWebmentions(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiWebmentionStatus(w http.ResponseWriter, r *http.Request) {
	var req struct{ Status string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if req.Status != "pending" && req.Status != "approved" && req.Status != "rejected" && req.Status != "spam" {
		writeError(w, http.StatusBadRequest, "invalid_status", "不支持的状态")
		return
	}
	if err := s.Store.SetWebmentionStatus(r.Context(), chi.URLParam(r, "id"), req.Status); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- content locks ----

func (s *Server) apiLockGet(w http.ResponseWriter, r *http.Request) {
	lock, err := s.Store.ContentLock(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if err == store.ErrNotFound {
			writeJSON(w, http.StatusOK, map[string]any{"lock": nil})
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lock": lock})
}

func (s *Server) apiLockAcquire(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	id := chi.URLParam(r, "id")
	c, cerr := s.Store.ContentByID(r.Context(), id)
	if cerr != nil {
		storeErr(w, cerr)
		return
	}
	if !s.canEdit(r, c) {
		writeError(w, http.StatusForbidden, "forbidden", "只能编辑自己的内容")
		return
	}
	lock, ok, err := s.Store.AcquireContentLock(r.Context(), id, u.ID, u.DisplayName, 15*time.Minute)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !ok && qBool(r, "force") && auth.Can(u.Role, auth.PermContentUpdateAny) && lock != nil {
		_ = s.Store.ReleaseContentLock(r.Context(), id, lock.UserID)
		lock, ok, err = s.Store.AcquireContentLock(r.Context(), id, u.ID, u.DisplayName, 15*time.Minute)
		if err != nil {
			storeErr(w, err)
			return
		}
	}
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]any{"lock": lock, "error": "locked_by_other"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lock": lock})
}

func (s *Server) apiLockRelease(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := s.Store.ReleaseContentLock(r.Context(), chi.URLParam(r, "id"), u.ID); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiLockEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "no_flush", "SSE 不可用")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	id := chi.URLParam(r, "id")
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	last := ""
	write := func() bool {
		lock, err := s.Store.ContentLock(r.Context(), id)
		cur := ""
		var payload any = nil
		if err == nil && lock != nil {
			cur = lock.UserID + "@" + lock.ExpiresAt.Format(time.RFC3339)
			payload = lock
		}
		if cur == last {
			return true
		}
		last = cur
		b, _ := json.Marshal(payload)
		if _, err := fmt.Fprintf(w, "event: lock\ndata: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !write() {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !write() {
				return
			}
		}
	}
}

// ---- static export ----

func (s *Server) apiStaticExport(w http.ResponseWriter, r *http.Request) {
	base := strings.TrimRight(s.siteBase(r), "/")
	dir := filepath.Join(s.Cfg.DataDir, "export")
	_ = os.MkdirAll(dir, 0o755)
	paths := []string{"/"}
	for _, seg := range []string{"/sitemap-posts.xml", "/sitemap-pages.xml"} {
		resp, err := http.Get(base + seg)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		for _, line := range strings.Split(string(b), "<loc>") {
			if i := strings.Index(line, "</loc>"); i > 0 {
				u := strings.TrimSpace(line[:i])
				if pu, err := url.Parse(u); err == nil {
					paths = append(paths, pu.Path)
				}
			}
		}
	}
	seen := map[string]bool{}
	cl := &http.Client{Timeout: 10 * time.Second}
	count, failed := 0, 0
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		resp, err := cl.Get(base + p)
		if err != nil {
			failed++
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			failed++
			continue
		}
		name := strings.Trim(p, "/")
		if name == "" {
			name = "index"
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(p, "/") {
			target = filepath.Join(dir, filepath.FromSlash(name), "index.html")
		} else if filepath.Ext(target) == "" {
			target = target + ".html"
		}
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
		if err := os.WriteFile(target, b, 0o644); err != nil {
			failed++
			continue
		}
		count++
	}
	assets, _ := s.copyExportAssets(dir)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dir": dir, "exported": count, "failed": failed, "assets": assets})
}

// ---- OAuth (reader login via GitHub / Google / OIDC) ----

func (s *Server) oauthConfig(ctx context.Context, provider string) (clientID, secret, authURL, tokenURL, userURL string) {
	st := s.Store.Settings(ctx)
	switch provider {
	case "github":
		return st["oauth.github_client_id"], st["oauth.github_secret"], "https://github.com/login/oauth/authorize", "https://github.com/login/oauth/access_token", "https://api.github.com/user"
	case "google":
		return st["oauth.google_client_id"], st["oauth.google_secret"], "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", "https://www.googleapis.com/oauth2/v3/userinfo"
	case "oidc":
		issuer := strings.TrimRight(strings.TrimSpace(st["oauth.oidc_issuer"]), "/")
		return st["oauth.oidc_client_id"], st["oauth.oidc_secret"], issuer + "/authorize", issuer + "/token", issuer + "/userinfo"
	case "wechat":
		return st["oauth.wechat_appid"], st["oauth.wechat_secret"], "https://open.weixin.qq.com/connect/qrconnect",
			"https://api.weixin.qq.com/sns/oauth2/access_token", "https://api.weixin.qq.com/sns/userinfo"
	}
	return
}

func (s *Server) oauthRedirectURI(ctx context.Context, provider string) string {
	return strings.TrimRight(s.baseURLFor(ctx), "/") + "/api/v1/oauth/" + provider + "/callback"
}

func (s *Server) apiOAuthStart(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	id, secret, authURL, _, _ := s.oauthConfig(r.Context(), provider)
	if id == "" || secret == "" || authURL == "" {
		writeError(w, http.StatusBadRequest, "oauth_not_configured", "该登录方式未配置")
		return
	}
	state := randomToken(16)
	next := r.URL.Query().Get("next")
	if next == "" {
		next = "/"
	}
	_ = s.Store.CreateOAuthState(r.Context(), store.HashToken(state), provider, next, 10*time.Minute)
	scope := "read:user user:email"
	if provider == "google" || provider == "oidc" {
		scope = "openid email profile"
	}
	q := url.Values{}
	if provider == "wechat" {
		q.Set("appid", id)
		q.Set("redirect_uri", s.oauthRedirectURI(r.Context(), provider))
		q.Set("response_type", "code")
		q.Set("scope", "snsapi_login")
		q.Set("state", state)
		http.Redirect(w, r, authURL+"?"+q.Encode()+"#wechat_redirect", http.StatusFound)
		return
	}
	q.Set("client_id", id)
	q.Set("redirect_uri", s.oauthRedirectURI(r.Context(), provider))
	q.Set("state", state)
	q.Set("scope", scope)
	q.Set("response_type", "code")
	http.Redirect(w, r, authURL+"?"+q.Encode(), http.StatusFound)
}

func (s *Server) apiOAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		writeError(w, http.StatusBadRequest, "missing_params", "缺少授权参数")
		return
	}
	_, next, err := s.Store.ConsumeOAuthState(r.Context(), store.HashToken(state))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_state", "state 无效或已过期")
		return
	}
	id, secret, _, tokenURL, userURL := s.oauthConfig(r.Context(), provider)
	if id == "" {
		writeError(w, http.StatusBadRequest, "oauth_not_configured", "该登录方式未配置")
		return
	}
	if provider == "wechat" {
		cl := &http.Client{Timeout: 10 * time.Second}
		tq := url.Values{}
		tq.Set("appid", id)
		tq.Set("secret", secret)
		tq.Set("code", code)
		tq.Set("grant_type", "authorization_code")
		resp, err := cl.Get(tokenURL + "?" + tq.Encode())
		if err != nil {
			writeError(w, http.StatusBadGateway, "token_failed", "换取 token 失败")
			return
		}
		tb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		var tok struct {
			AccessToken string `json:"access_token"`
			OpenID      string `json:"openid"`
		}
		_ = json.Unmarshal(tb, &tok)
		if tok.AccessToken == "" || tok.OpenID == "" {
			writeError(w, http.StatusBadGateway, "token_failed", "微信 token 响应无效")
			return
		}
		uq := url.Values{}
		uq.Set("access_token", tok.AccessToken)
		uq.Set("openid", tok.OpenID)
		uq.Set("lang", "zh_CN")
		uresp, err := cl.Get(userURL + "?" + uq.Encode())
		if err != nil {
			writeError(w, http.StatusBadGateway, "userinfo_failed", "获取微信用户信息失败")
			return
		}
		ub, _ := io.ReadAll(io.LimitReader(uresp.Body, 1<<20))
		uresp.Body.Close()
		var info struct {
			OpenID   string `json:"openid"`
			UnionID  string `json:"unionid"`
			Nickname string `json:"nickname"`
		}
		_ = json.Unmarshal(ub, &info)
		uid := info.UnionID
		if uid == "" {
			uid = info.OpenID
		}
		if uid == "" {
			uid = tok.OpenID
		}
		email := strings.ToLower("wechat_" + uid + "@wechat.local")
		rd, err := s.Store.ReaderByEmail(r.Context(), email)
		if err != nil {
			name := info.Nickname
			if name == "" {
				name = "微信用户"
			}
			rd, err = s.Store.CreateReader(r.Context(), email, name, "")
			if err != nil {
				storeErr(w, err)
				return
			}
		}
		if rd.Status != "active" {
			writeError(w, http.StatusForbidden, "disabled", "账号已停用")
			return
		}
		t := randomToken(24)
		_ = s.Store.CreateReaderSession(r.Context(), store.HashToken(t), rd.ID, 30*24*time.Hour)
		s.setReaderCookie(w, t)
		http.Redirect(w, r, next, http.StatusFound)
		return
	}
	form := url.Values{}
	form.Set("client_id", id)
	form.Set("client_secret", secret)
	form.Set("code", code)
	form.Set("redirect_uri", s.oauthRedirectURI(r.Context(), provider))
	form.Set("grant_type", "authorization_code")
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	cl := &http.Client{Timeout: 10 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "token_failed", "换取 token 失败")
		return
	}
	tb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tb, &tok)
	if tok.AccessToken == "" {
		writeError(w, http.StatusBadGateway, "token_failed", "token 响应无效")
		return
	}
	uReq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, userURL, nil)
	uReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	uReq.Header.Set("Accept", "application/json")
	uResp, err := cl.Do(uReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "userinfo_failed", "获取用户信息失败")
		return
	}
	ub, _ := io.ReadAll(io.LimitReader(uResp.Body, 1<<20))
	uResp.Body.Close()
	var info struct {
		Email string `json:"email"`
		Mail  string `json:"mail"`
		Name  string `json:"name"`
		Login string `json:"login"`
	}
	_ = json.Unmarshal(ub, &info)
	email := info.Email
	if email == "" {
		email = info.Mail
	}
	if email == "" && provider == "github" {
		// GitHub may hide email on /user; fetch /user/emails
		req2, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://api.github.com/user/emails", nil)
		req2.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		req2.Header.Set("Accept", "application/json")
		if r2, err := cl.Do(req2); err == nil {
			b2, _ := io.ReadAll(io.LimitReader(r2.Body, 1<<20))
			r2.Body.Close()
			var list []struct {
				Email    string `json:"email"`
				Primary  bool   `json:"primary"`
				Verified bool   `json:"verified"`
			}
			_ = json.Unmarshal(b2, &list)
			for _, e := range list {
				if e.Primary && e.Verified {
					email = e.Email
					break
				}
			}
		}
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		writeError(w, http.StatusBadRequest, "no_email", "第三方账号没有可用邮箱")
		return
	}
	rd, err := s.Store.ReaderByEmail(r.Context(), email)
	if err != nil {
		name := info.Name
		if name == "" {
			name = info.Login
		}
		rd, err = s.Store.CreateReader(r.Context(), email, name, "")
		if err != nil {
			storeErr(w, err)
			return
		}
	}
	if rd.Status != "active" {
		writeError(w, http.StatusForbidden, "disabled", "账号已停用")
		return
	}
	t := randomToken(24)
	_ = s.Store.CreateReaderSession(r.Context(), store.HashToken(t), rd.ID, 30*24*time.Hour)
	s.setReaderCookie(w, t)
	http.Redirect(w, r, next, http.StatusFound)
}

// memberGate blocks access to members-only content unless the reader is a member
// or an admin user is logged in. It returns true when the request was handled.
func (s *Server) memberGate(w http.ResponseWriter, r *http.Request, c *model.Content) bool {
	if c == nil || normalizeAccess(c.Access) != "members" {
		return false
	}
	if userFrom(r) != nil {
		return false
	}
	if rd := s.readerFrom(r); rd != nil && rd.IsMember() {
		return false
	}
	if s.validPreview(r, c.ID) {
		return false
	}
	next := url.QueryEscape(r.URL.RequestURI())
	if rd := s.readerFrom(r); rd != nil {
		http.Redirect(w, r, "/reader?need=member&next="+next, http.StatusFound)
	} else {
		http.Redirect(w, r, "/reader/login?next="+next, http.StatusFound)
	}
	return true
}

var _ = base64.StdEncoding
