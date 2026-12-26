package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"kernpad/internal/mailer"
	"kernpad/internal/model"
)

func pickText(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// notifyCommentEmail tells owners/admins that a comment needs attention.
// It runs in a goroutine and never blocks or fails the visitor's request.
func (s *Server) notifyCommentEmail(c *model.Content, cm *model.Comment) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st := s.Store.Settings(ctx)
	cfg := mailer.FromSettings(st)
	if !cfg.Ready() {
		return
	}
	users, err := s.Store.ListUsers(ctx, "", 200)
	if err != nil {
		return
	}
	base := strings.TrimRight(s.Cfg.BaseURL, "/")
	if base == "" {
		base = strings.TrimRight(st["site.url"], "/")
	}
	link := base + "/admin/comments"
	if base == "" {
		link = "/admin/comments"
	}
	msg := mailer.CommentNotification(pickText(st["site.title"], "Kernpad"), c.Title, cm.Author, cm.Body, link)
	msg = s.applyMailTpl(ctx, "comment", msg, map[string]string{
		"site": pickText(st["site.title"], "Kernpad"), "title": c.Title,
		"author": cm.Author, "body": cm.Body, "link": link,
	})
	sent := 0
	for _, u := range users {
		if u.Email == "" || (u.Role != "owner" && u.Role != "admin") {
			continue
		}
		if err := s.sendMail(ctx, u.Email, msg); err == nil {
			sent++
		}
	}
	if sent > 0 {
		s.Logger.Info("comment notification mailed", "to_admins", sent, "comment", cm.ID)
	}
}

// apiMailTest sends the connectivity-check email to the requested address (or
// the current account's own address when omitted).
func (s *Server) apiMailTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To string `json:"to"`
	}
	_ = decodeJSON(r, &in)
	ctx := r.Context()
	owner := userFrom(r)
	to := strings.TrimSpace(in.To)
	if to == "" && owner != nil {
		to = owner.Email
	}
	if !strings.Contains(to, "@") {
		writeError(w, http.StatusBadRequest, "bad_email", "请填写有效的收件邮箱")
		return
	}
	st := s.Store.Settings(ctx)
	cfg := mailer.FromSettings(st)
	if !cfg.Ready() {
		writeError(w, http.StatusBadRequest, "mail_not_ready", "请先在设置中启用邮件服务")
		return
	}
	base := strings.TrimRight(s.Cfg.BaseURL, "/")
	if base == "" {
		base = strings.TrimRight(st["site.url"], "/")
	}
	msg := mailer.TestEmail(pickText(st["site.title"], "Kernpad"), base+"/admin/settings")
	if err := s.sendMail(ctx, to, msg); err != nil {
		s.Logger.Warn("mail test failed", "err", err)
		writeError(w, http.StatusBadGateway, "mail_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "to": to})
}
