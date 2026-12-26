package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// ---------- two factor authentication ----------

// passSecondFactor enforces TOTP (or a recovery code) when the account has it
// configured. It writes the response itself and reports whether login may
// continue.
func (s *Server) passSecondFactor(w http.ResponseWriter, r *http.Request, u *model.User, req loginReq) bool {
	ctx := r.Context()
	secret, err := s.Store.UserTOTPSecret(ctx, u.ID)
	totpOn := err == nil && secret != "" && !strings.HasPrefix(secret, "pending:")
	emailOn := s.emailOTPEnabled(ctx, u)
	if !totpOn && !emailOn {
		return true
	}
	code := strings.TrimSpace(req.Code)

	if code == "" {
		if req.Challenge != "" {
			s.Store.TouchLoginChallenge(ctx, req.Challenge)
		}
		challenge, err := s.Store.CreateLoginChallenge(ctx, u.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "challenge_failed", "无法开始二次验证")
			return false
		}
		if !totpOn && emailOn {
			otp, err := randomLoginCode()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "challenge_failed", "无法生成验证码")
				return false
			}
			if err := s.Store.CreateEmailOTP(ctx, challenge, store.HashToken(otp), loginCodeTTL); err != nil {
				writeError(w, http.StatusInternalServerError, "challenge_failed", "无法保存验证码")
				return false
			}
			if err := s.sendLoginCode(ctx, u, otp); err != nil {
				s.Logger.Warn("email otp send failed", "err", err)
				writeError(w, http.StatusBadGateway, "mail_failed", "验证码邮件发送失败，请检查 SMTP 设置")
				return false
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"two_factor": true,
				"challenge":  challenge,
				"method":     "email",
				"message":    "验证码已发送到 " + maskEmail(u.Email) + "，10 分钟内有效",
			})
			return false
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"two_factor": true,
			"challenge":  challenge,
			"method":     "totp",
			"message":    "请输入身份验证器中的 6 位验证码，或使用恢复码",
		})
		return false
	}

	if req.Challenge != "" {
		owner, err := s.Store.LoginChallenge(ctx, req.Challenge)
		if err != nil || owner != u.ID {
			writeError(w, http.StatusUnauthorized, "invalid_code", "验证会话已过期，请重新登录")
			return false
		}
	}

	if !totpOn && emailOn {
		if s.verifyEmailCode(ctx, req.Challenge, code) {
			if req.Challenge != "" {
				s.Store.DeleteLoginChallenge(ctx, req.Challenge)
			}
			s.audit(r.WithContext(context.WithValue(ctx, ctxUser, u)), "login_email_otp", "user", u.ID, "邮箱验证码通过")
			return true
		}
		if req.Challenge != "" {
			s.Store.TouchLoginChallenge(ctx, req.Challenge)
		}
		writeError(w, http.StatusUnauthorized, "invalid_code", "验证码不正确或已过期")
		return false
	}

	if auth.VerifyTOTP(secret, code, time.Now()) {
		if req.Challenge != "" {
			s.Store.DeleteLoginChallenge(ctx, req.Challenge)
		}
		s.audit(r.WithContext(context.WithValue(ctx, ctxUser, u)), "login_2fa", "user", u.ID, "二次验证通过")
		return true
	}
	if ok, _ := s.Store.UseRecoveryCode(ctx, u.ID, store.HashToken(normalizeRecovery(code))); ok {
		if req.Challenge != "" {
			s.Store.DeleteLoginChallenge(ctx, req.Challenge)
		}
		s.audit(r.WithContext(context.WithValue(ctx, ctxUser, u)), "login_recovery", "user", u.ID, "使用恢复码登录")
		return true
	}
	if req.Challenge != "" {
		s.Store.TouchLoginChallenge(ctx, req.Challenge)
	}
	writeError(w, http.StatusUnauthorized, "invalid_code", "验证码不正确，请重试")
	return false
}

func normalizeRecovery(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	code = strings.ReplaceAll(code, "-", "")
	code = strings.ReplaceAll(code, " ", "")
	return code
}

func recoveryHash(code string) string { return store.HashToken(normalizeRecovery(code)) }

// apiTOTPStatus reports whether the current account has 2FA enabled and how
// many recovery codes remain.
func (s *Server) apiTOTPStatus(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	secret, _ := s.Store.UserTOTPSecret(r.Context(), u.ID)
	enabled := secret != "" && !strings.HasPrefix(secret, "pending:")
	n, _ := s.Store.CountRecoveryCodes(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "recovery_codes": n, "pending": strings.HasPrefix(secret, "pending:")})
}

// apiTOTPSetup starts enrolment: a pending secret is stored (never activated)
// and the otpauth URL is returned for the authenticator app.
func (s *Server) apiTOTPSetup(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if secret, _ := s.Store.UserTOTPSecret(r.Context(), u.ID); secret != "" && !strings.HasPrefix(secret, "pending:") {
		writeError(w, http.StatusBadRequest, "already_enabled", "二次验证已开启")
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "totp_failed", "无法生成密钥")
		return
	}
	if err := s.Store.SetUserTOTP(r.Context(), u.ID, "pending:"+secret); err != nil {
		writeError(w, http.StatusInternalServerError, "totp_failed", "无法保存密钥")
		return
	}
	label := url.PathEscape("Kernpad:" + u.Username)
	otpauth := fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=Kernpad&algorithm=SHA1&digits=6&period=30", label, secret)
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret, "otpauth_url": otpauth, "issuer": "Kernpad", "account": u.Username})
}

// apiTOTPConfirm verifies the first code and activates 2FA, returning the
// recovery codes once.
func (s *Server) apiTOTPConfirm(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "验证码格式不正确")
		return
	}
	secret, err := s.Store.UserTOTPSecret(r.Context(), u.ID)
	if err != nil || !strings.HasPrefix(secret, "pending:") {
		writeError(w, http.StatusBadRequest, "not_pending", "请先开始绑定")
		return
	}
	secret = strings.TrimPrefix(secret, "pending:")
	if !auth.VerifyTOTP(secret, req.Code, time.Now()) {
		writeError(w, http.StatusBadRequest, "invalid_code", "验证码不正确，请检查手机时间后重试")
		return
	}
	if err := s.Store.SetUserTOTP(r.Context(), u.ID, secret); err != nil {
		writeError(w, http.StatusInternalServerError, "totp_failed", "无法启用二次验证")
		return
	}
	codes := auth.GenerateRecoveryCodes(10)
	hashes := make([]string, 0, len(codes))
	for _, c := range codes {
		hashes = append(hashes, recoveryHash(c))
	}
	if err := s.Store.ReplaceRecoveryCodes(r.Context(), u.ID, hashes); err != nil {
		writeError(w, http.StatusInternalServerError, "totp_failed", "无法生成恢复码")
		return
	}
	s.audit(r, "totp_enable", "user", u.ID, "开启二次验证")
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "recovery_codes": codes})
}

// apiTOTPDisable turns 2FA off after re-checking the account password.
func (s *Server) apiTOTPDisable(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil || !auth.VerifyPassword(u.PasswordHash, req.Password) {
		writeError(w, http.StatusForbidden, "invalid_password", "密码不正确")
		return
	}
	if err := s.Store.SetUserTOTP(r.Context(), u.ID, ""); err != nil {
		writeError(w, http.StatusInternalServerError, "totp_failed", "无法关闭二次验证")
		return
	}
	_ = s.Store.ReplaceRecoveryCodes(r.Context(), u.ID, nil)
	s.audit(r, "totp_disable", "user", u.ID, "关闭二次验证")
	writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
}

// ---------- API tokens ----------

func (s *Server) apiTokenList(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	tokens, err := s.Store.ListAPITokens(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if tokens == nil {
		tokens = []store.APIToken{}
	}
	writeJSON(w, http.StatusOK, tokens)
}

func (s *Server) apiTokenCreate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Name        string `json:"name"`
		Scopes      string `json:"scopes"`
		ExpiresDays int    `json:"expires_days"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if uHasTOTP, _ := s.Store.UserTOTPSecret(r.Context(), u.ID); uHasTOTP == "" {
		// Tokens are a standing credential; require 2FA enrolment first for
		// admins and super admins so a leaked password is not enough.
		if u.Role == model.RoleSuperAdmin || u.Role == model.RoleAdmin {
			writeError(w, http.StatusForbidden, "totp_required", "请先开启二次验证，再创建 API Token")
			return
		}
	}
	var expires *time.Time
	if req.ExpiresDays > 0 && req.ExpiresDays <= 3650 {
		t := time.Now().Add(time.Duration(req.ExpiresDays) * 24 * time.Hour)
		expires = &t
	}
	tok, plain, err := s.Store.CreateAPIToken(r.Context(), u.ID, req.Name, req.Scopes, expires)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_failed", err.Error())
		return
	}
	s.audit(r, "token_create", "api_token", tok.ID, "创建 API Token: "+tok.Name)
	writeJSON(w, http.StatusCreated, map[string]any{"token": tok, "plain": plain})
}

func (s *Server) apiTokenDelete(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	id := routeParam(r, "id")
	if err := s.Store.RevokeAPIToken(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Token 不存在")
		return
	}
	s.audit(r, "token_revoke", "api_token", id, "吊销 API Token")
	w.WriteHeader(http.StatusNoContent)
}

// ---------- webhooks ----------

type webhookReq struct {
	URL    string   `json:"url"`
	Secret string   `json:"secret"`
	Events []string `json:"events"`
	Active *bool    `json:"active"`
}

func validateWebhookURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errors.New("Webhook URL 需要完整的 http(s) 地址")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("Webhook 只支持 http/https")
	}
	return nil
}

func (s *Server) apiWebhookList(w http.ResponseWriter, r *http.Request) {
	hooks, err := s.Store.ListWebhooks(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if hooks == nil {
		hooks = []*store.Webhook{}
	}
	writeJSON(w, http.StatusOK, hooks)
}

func (s *Server) apiWebhookCreate(w http.ResponseWriter, r *http.Request) {
	var req webhookReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := validateWebhookURL(req.URL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	if err := s.checkOutbound(r.Context(), req.URL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	events := req.Events
	if len(events) == 0 {
		events = []string{"content.published", "comment.created", "backup.created"}
	}
	hook, err := s.Store.CreateWebhook(r.Context(), req.URL, req.Secret, events)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "webhook_create", "webhook", hook.ID, "创建 Webhook: "+hook.URL)
	writeJSON(w, http.StatusCreated, hook)
}

func (s *Server) apiWebhookUpdate(w http.ResponseWriter, r *http.Request) {
	id := routeParam(r, "id")
	var req webhookReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := validateWebhookURL(req.URL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	if err := s.checkOutbound(r.Context(), req.URL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	if err := s.Store.UpdateWebhook(r.Context(), id, req.URL, req.Secret, req.Events, active); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook 不存在")
		return
	}
	s.audit(r, "webhook_update", "webhook", id, "更新 Webhook")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiWebhookDelete(w http.ResponseWriter, r *http.Request) {
	id := routeParam(r, "id")
	if err := s.Store.DeleteWebhook(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	s.audit(r, "webhook_delete", "webhook", id, "删除 Webhook")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	id := routeParam(r, "id")
	list, err := s.Store.ListWebhookDeliveries(r.Context(), id, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if list == nil {
		list = []*store.WebhookDelivery{}
	}
	writeJSON(w, http.StatusOK, list)
}

// apiWebhookTest enqueues a synthetic event so operators can verify endpoint
// connectivity and signature handling.
func (s *Server) apiWebhookTest(w http.ResponseWriter, r *http.Request) {
	id := routeParam(r, "id")
	hook, err := s.Store.WebhookByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook 不存在")
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"event":       "webhook.test",
		"occurred_at": time.Now().UTC().Format(time.RFC3339),
		"data":        map[string]any{"message": "这是一条来自 Kernpad 的测试事件"},
	})
	d, err := s.Store.CreateWebhookDelivery(r.Context(), hook.ID, "webhook.test", string(payload))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	go s.deliverWebhook(context.Background(), d)
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": true, "delivery": d.ID})
}

// ---------- event dispatch ----------

func (s *Server) emit(event string, data map[string]any) {
	hooks, err := s.Store.ListWebhooks(context.Background())
	if err != nil || len(hooks) == 0 {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"event":       event,
		"occurred_at": time.Now().UTC().Format(time.RFC3339),
		"data":        data,
	})
	if err != nil {
		return
	}
	for _, h := range hooks {
		if !h.Match(event) {
			continue
		}
		d, err := s.Store.CreateWebhookDelivery(context.Background(), h.ID, event, string(payload))
		if err != nil {
			continue
		}
		go s.deliverWebhook(context.Background(), d)
	}
}

func (s *Server) deliverWebhook(ctx context.Context, d *store.WebhookDelivery) {
	hook, err := s.Store.WebhookByID(ctx, d.WebhookID)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook.URL, bytes.NewReader([]byte(d.Payload)))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kernpad-Webhook/"+s.Version)
	req.Header.Set("X-Kernpad-Event", d.Event)
	req.Header.Set("X-Kernpad-Delivery", d.ID)
	if hook.Secret != "" {
		mac := hmac.New(sha256.New, []byte(hook.Secret))
		mac.Write([]byte(d.Payload))
		req.Header.Set("X-Kernpad-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	attempts := d.Attempts + 1
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_ = s.Store.FinishDelivery(ctx, d.ID, "success", attempts, resp.StatusCode, "", nil)
			return
		}
		_ = s.Store.FinishDelivery(ctx, d.ID, "failed", attempts, resp.StatusCode, fmt.Sprintf("HTTP %d", resp.StatusCode), s.nextRetry(attempts))
		return
	}
	_ = s.Store.FinishDelivery(ctx, d.ID, "failed", attempts, 0, err.Error(), s.nextRetry(attempts))
}

// nextRetry returns the backoff schedule, or nil after five attempts.
func (s *Server) nextRetry(attempts int) *time.Time {
	if attempts >= 5 {
		return nil
	}
	delays := []time.Duration{2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour}
	t := time.Now().Add(delays[minInt(attempts-1, len(delays)-1)])
	return &t
}

func (s *Server) runWebhookRetries(ctx context.Context) {
	due, err := s.Store.DueDeliveries(ctx, 20)
	if err != nil || len(due) == 0 {
		return
	}
	for _, d := range due {
		s.deliverWebhook(ctx, d)
	}
}

// webhookEvents is used by the admin UI to offer a checkbox list.
func webhookEvents() []string {
	out := []string{"content.published", "content.updated", "comment.created", "backup.created", "user.created"}
	sort.Strings(out)
	return out
}
