package server

import (
	"context"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/mailer"
	"kernpad/internal/model"
)

// reviewMail sends review-queue emails in the background. It is best-effort:
// a missing SMTP config or a failed send never blocks the API call.
func (s *Server) reviewMail(kind string, c *model.Content, note string) {
	if c == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		st := s.Store.Settings(ctx)
		cfg := mailer.FromSettings(st)
		if !cfg.Ready() {
			return
		}
		site := pickText(st["site.title"], "Kernpad")
		base := strings.TrimRight(s.Cfg.BaseURL, "/")
		if base == "" {
			base = strings.TrimRight(st["site.url"], "/")
		}
		users, err := s.Store.ListUsers(ctx, "", 500)
		if err != nil {
			return
		}
		sent := 0
		switch kind {
		case "requested":
			link := base + "/admin/review"
			if base == "" {
				link = "/admin/review"
			}
			authorName := ""
			for _, u := range users {
				if u.ID == c.AuthorID {
					authorName = pickText(u.DisplayName, u.Username)
				}
			}
			msg := mailer.ReviewRequested(site, c.Title, authorName, note, link)
			msg = s.applyMailTpl(ctx, "review", msg, map[string]string{
				"site": site, "title": c.Title, "author": authorName, "note": note, "link": link,
			})
			for _, u := range users {
				if u.Email == "" || u.Status != "active" || !auth.Can(u.Role, auth.PermContentApprove) {
					continue
				}
				if err := s.sendMail(ctx, u.Email, msg); err == nil {
					sent++
				}
			}
		case "rejected":
			if c.AuthorID == "" {
				return
			}
			link := base + "/admin/content/" + c.ID
			if base == "" {
				link = "/admin/content/" + c.ID
			}
			msg := mailer.ReviewRejected(site, c.Title, note, link)
			msg = s.applyMailTpl(ctx, "rejected", msg, map[string]string{
				"site": site, "title": c.Title, "note": note, "link": link,
			})
			for _, u := range users {
				if u.ID != c.AuthorID || u.Email == "" || u.Status != "active" {
					continue
				}
				if err := s.sendMail(ctx, u.Email, msg); err == nil {
					sent++
				}
			}
		}
		if sent > 0 {
			s.Logger.Info("review notification mailed", "kind", kind, "to", sent, "content", c.ID)
		}
	}()
}
