package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/auth"
	"kernpad/internal/ids"
	"kernpad/internal/mailer"
	"kernpad/internal/model"
)

const mailQueueMaxAttempts = 5

// sendMail queues an email and performs one immediate delivery attempt so
// existing synchronous callers keep their current behaviour.
func (s *Server) sendMail(ctx context.Context, to string, msg mailer.Message) error {
	cfg := mailer.FromSettings(s.Store.Settings(ctx))
	if !cfg.Ready() {
		return errMailNotConfigured
	}
	if s.Store.Settings(ctx)["mail.queue"] == "0" {
		return mailer.SendMessage(cfg, to, msg)
	}
	item := &model.MailQueueItem{
		ID:      ids.New(),
		To:      to,
		Subject: msg.Subject,
		Text:    msg.Text,
		HTML:    msg.HTML,
		Status:  "queued",
	}
	if err := s.Store.EnqueueMail(ctx, item); err != nil {
		return mailer.SendMessage(cfg, to, msg)
	}
	return s.deliverMail(ctx, cfg, item)
}

type mailError string

func (e mailError) Error() string { return string(e) }

const errMailNotConfigured = mailError("邮件服务未配置或未启用")

func (s *Server) deliverMail(ctx context.Context, cfg mailer.Config, it *model.MailQueueItem) error {
	it.Attempts++
	err := mailer.SendMessage(cfg, it.To, mailer.Message{Subject: it.Subject, Text: it.Text, HTML: it.HTML})
	if err == nil {
		it.Status = "sent"
		it.SentAt = time.Now().UTC().Format(time.RFC3339)
		it.LastError = ""
	} else {
		msg := err.Error()
		if r := []rune(msg); len(r) > 500 {
			msg = string(r[:500])
		}
		it.LastError = msg
		if it.Attempts >= mailQueueMaxAttempts {
			it.Status = "failed"
			it.NextAttemptAt = ""
		} else {
			it.Status = "queued"
			backoff := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
			idx := it.Attempts - 1
			if idx >= len(backoff) {
				idx = len(backoff) - 1
			}
			if idx < 0 {
				idx = 0
			}
			it.NextAttemptAt = time.Now().UTC().Add(backoff[idx]).Format(time.RFC3339)
		}
	}
	_ = s.Store.UpdateMailQueue(ctx, it)
	return err
}

// processMailQueue delivers due queued mails; called from the background worker.
func (s *Server) processMailQueue(ctx context.Context) {
	cfg := mailer.FromSettings(s.Store.Settings(ctx))
	if !cfg.Ready() {
		return
	}
	items, err := s.Store.DueMailQueue(ctx, 20)
	if err != nil || len(items) == 0 {
		return
	}
	for _, it := range items {
		_ = s.deliverMail(ctx, cfg, it)
	}
}

func (s *Server) apiOpsMailQueue(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListMailQueue(r.Context(), 200)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) apiOpsMailQueueRetry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.RetryMailQueue(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "mail.queue_retry", "mail", id, "重试邮件")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiOpsMailQueueDelete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.DeleteMailQueue(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "mail.queue_delete", "mail", id, "删除邮件队列项")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleMailBounce is the public one-click bounce endpoint embedded in emails.
func (s *Server) handleMailBounce(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(s.Store.Settings(r.Context())["mail.bounce_token"])
	if token == "" || chi.URLParam(r, "token") != token {
		writeError(w, http.StatusNotFound, "not_found", "链接无效")
		return
	}
	email := strings.TrimSpace(r.URL.Query().Get("email"))
	if email != "" {
		_ = s.Store.MarkNewsletterBounced(r.Context(), email)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>已处理</title><body style="font-family:system-ui;padding:48px;text-align:center"><h1>已处理退信</h1><p>该邮箱已停止接收邮件。</p></body>`))
}

func (s *Server) mailDeliveryPublicRoutes(api chi.Router) {
	api.Post("/mail/bounce/{token}", s.handleMailBounce)
	api.Post("/reader/resend-verify", s.apiReaderResendVerify)
	api.Group(func(priv chi.Router) {
		priv.Use(s.RequireAuth)
		priv.Use(s.CSRF)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Get("/ops/mail-queue", s.apiOpsMailQueue)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/ops/mail-queue/{id}/retry", s.apiOpsMailQueueRetry)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Delete("/ops/mail-queue/{id}", s.apiOpsMailQueueDelete)
		priv.With(s.RequirePerm(auth.PermSettingsWrite)).Post("/market/center/upload", s.apiMarketCenterUpload)
	})
}
