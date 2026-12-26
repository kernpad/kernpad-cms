package server

import (
	"net/http"
	"strings"
	"time"

	"kernpad/internal/mailer"
	"kernpad/internal/store"
)

// apiReaderResendVerify re-sends the email verification link. Response is
// intentionally generic so it cannot be used to enumerate registered emails.
func (s *Server) apiReaderResendVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	_ = decodeJSON(r, &req)
	generic := map[string]any{"ok": true, "message": "如果该邮箱需要验证，验证邮件已发送，请查收"}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	if s.limiter != nil && !s.limiter.Allow("verify:"+clientIP(r), 0.0167, 5) {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	st := s.Store.Settings(r.Context())
	if st["readers.enabled"] == "0" || st["readers.verify_email"] != "1" {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	cfg := mailer.FromSettings(st)
	if !cfg.Ready() {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	rd, err := s.Store.ReaderByEmail(r.Context(), email)
	if err != nil || rd.Status != "active" || rd.EmailVerified {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	token := randomToken(24)
	if err := s.Store.CreateMagicLink(r.Context(), email, store.HashToken(token), 24*time.Hour); err != nil {
		writeJSON(w, http.StatusOK, generic)
		return
	}
	link := strings.TrimRight(s.baseURLFor(r.Context()), "/") + "/api/v1/reader/magic/verify?token=" + strings.TrimSpace(token)
	site := pickText(st["site.title"], "Kernpad")
	msg := s.applyMailTpl(r.Context(), "verify", mailer.Message{
		Subject: "请验证你的邮箱",
		Text:    "请点击下面的链接验证邮箱（24 小时内有效）：\n\n" + link,
	}, map[string]string{"site": site, "link": link, "email": email})
	_ = s.sendMail(r.Context(), email, msg)
	writeJSON(w, http.StatusOK, generic)
}
