package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/mailin"
	"kernpad/internal/model"
)

func (s *Server) mailinConfig(ctx context.Context) mailin.Config {
	st := s.Store.Settings(ctx)
	port, _ := strconv.Atoi(strings.TrimSpace(st["mailin.port"]))
	return mailin.Config{
		Host:     strings.TrimSpace(st["mailin.host"]),
		Port:     port,
		Username: strings.TrimSpace(st["mailin.username"]),
		Password: st["mailin.password"],
		Mailbox:  strings.TrimSpace(st["mailin.mailbox"]),
		TLS:      st["mailin.tls"] != "0",
	}
}

// pollMailin imports unseen mail as drafts. It runs every few minutes and is
// a no-op unless mailin.enabled=1.
func (s *Server) pollMailin(ctx context.Context) {
	if s.Store.Settings(ctx)["mailin.enabled"] != "1" {
		return
	}
	cfg := s.mailinConfig(ctx)
	if cfg.Host == "" || cfg.Username == "" {
		return
	}
	msgs, err := mailin.FetchUnseen(ctx, cfg, 20)
	if err != nil {
		s.Logger.Warn("mailin fetch failed", "err", err)
		return
	}
	if len(msgs) == 0 {
		return
	}
	users, _ := s.Store.ListUsers(ctx, "", 200)
	author := ""
	for _, u := range users {
		if u.Role == model.RoleSuperAdmin && u.Status == "active" {
			author = u.ID
			break
		}
	}
	if author == "" {
		return
	}
	created := 0
	seqs := make([]uint32, 0, len(msgs))
	for _, m := range msgs {
		if s.Store.Settings(ctx)["mail.bounce_imap"] == "1" && mailin.IsBounce(m.Raw) {
			continue
		}
		seqs = append(seqs, m.Seq)
		if s.Store.MailinSeen(ctx, m.MessageID) {
			continue
		}
		title := strings.TrimSpace(m.Subject)
		if title == "" {
			title = "邮件投稿"
		}
		if len([]rune(title)) > 90 {
			title = string([]rune(title)[:90])
		}
		body := strings.TrimSpace(m.Text)
		if body == "" {
			_ = s.Store.MarkMailinSeen(ctx, m.MessageID)
			continue
		}
		footer := "\n\n---\n"
		if m.From != "" {
			footer += "来自邮件投稿：" + m.From
		}
		c := &model.Content{
			Type:       "post",
			Title:      title,
			ContentRaw: body + footer,
			Status:     model.ContentDraft,
			AuthorID:   author,
		}
		if err := s.Store.CreateContent(ctx, c); err != nil {
			s.Logger.Warn("mailin create draft failed", "err", err, "subject", title)
			continue
		}
		_ = s.Store.MarkMailinSeen(ctx, m.MessageID)
		created++
	}
	if created > 0 {
		s.Logger.Info("mailin imported", "drafts", created)
		s.addAdminNotifications(ctx, "mailin", "收到邮件投稿", fmt.Sprintf("已导入 %d 封邮件为草稿", created), "/admin/content?status=draft")
	}
	if err := mailin.MarkSeen(ctx, cfg, seqs); err != nil {
		s.Logger.Warn("mailin mark seen failed", "err", err)
	}
}

// pollBounces reads unseen IMAP messages and marks newsletter subscribers as
// bounced when they look like delivery status notifications. It shares the
// mailin.* IMAP configuration and is a no-op unless mail.bounce_imap=1.
func (s *Server) pollBounces(ctx context.Context) {
	st := s.Store.Settings(ctx)
	if st["mail.bounce_imap"] != "1" {
		return
	}
	cfg := s.mailinConfig(ctx)
	if cfg.Host == "" || cfg.Username == "" {
		return
	}
	msgs, err := mailin.FetchUnseen(ctx, cfg, 50)
	if err != nil {
		s.Logger.Warn("bounce imap fetch failed", "err", err)
		return
	}
	seqs := make([]uint32, 0)
	bounced := 0
	for _, m := range msgs {
		if !mailin.IsBounce(m.Raw) {
			continue
		}
		recips := mailin.BounceRecipients(m.Raw)
		for _, addr := range recips {
			if err := s.Store.MarkNewsletterBounced(ctx, addr); err == nil {
				bounced++
			}
		}
		if len(recips) == 0 {
			s.Logger.Warn("bounce mail without recipient", "subject", m.Subject)
		}
		seqs = append(seqs, m.Seq)
	}
	if len(seqs) == 0 {
		return
	}
	if err := mailin.MarkSeen(ctx, cfg, seqs); err != nil {
		s.Logger.Warn("bounce imap mark seen failed", "err", err)
	}
	if bounced > 0 {
		s.Logger.Info("bounce addresses marked", "count", bounced)
		s.addAdminNotifications(ctx, "mailin", "处理邮件退信", fmt.Sprintf("已将 %d 个订阅邮箱标记为退信", bounced), "/admin/settings?group=mail")
	}
}

// apiMailinTest checks the IMAP login and returns the unseen count.
func (s *Server) apiMailinTest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	n, err := mailin.TestConnection(ctx, s.mailinConfig(r.Context()))
	if err != nil {
		writeError(w, http.StatusBadGateway, "mailin_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unseen": n})
}

// apiMailinPoll runs one import cycle immediately.
func (s *Server) apiMailinPoll(w http.ResponseWriter, r *http.Request) {
	s.pollMailin(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
