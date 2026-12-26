package server

import (
	"context"
	"net/url"
	"strings"
	"time"

	"kernpad/internal/mailer"
	"kernpad/internal/model"
	"kernpad/internal/storage"
)

// notifyVisitorComment is called after a comment is approved. Parent comments
// produce a "someone replied" mail to the parent author; top-level comments
// produce a "your comment is live" mail. It never blocks the request.
func (s *Server) notifyVisitorComment(commentID string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		st := s.Store.Settings(ctx)
		if st["comments.visitor_mail"] != "1" {
			return
		}
		cfg := mailer.FromSettings(st)
		if !cfg.Ready() {
			return
		}
		cm, err := s.Store.CommentByID(ctx, commentID)
		if err != nil || strings.TrimSpace(cm.Email) == "" {
			return
		}
		base := strings.TrimRight(s.Cfg.BaseURL, "/")
		if base == "" {
			base = strings.TrimRight(st["site.url"], "/")
		}
		var c *model.Content
		if cm.ContentID != "" {
			c, _ = s.Store.ContentByID(ctx, cm.ContentID)
		}
		title := ""
		link := base + "/"
		if c != nil {
			title = c.Title
			p := c.URL()
			if base != "" {
				link = base + p
			} else {
				link = p
			}
		}
		site := pickText(st["site.title"], "Kernpad")

		var msg mailer.Message
		if cm.ParentID != "" {
			parent, err := s.Store.CommentByID(ctx, cm.ParentID)
			if err != nil || strings.TrimSpace(parent.Email) == "" {
				return
			}
			if strings.EqualFold(parent.Email, cm.Email) {
				return
			}
			msg = mailer.CommentReply(st["site.language"], site, title, cm.Author, cm.Body, link)
			msg = s.applyMailTpl(ctx, "reply", msg, map[string]string{
				"site": site, "title": title, "author": cm.Author, "body": cm.Body, "link": link,
			})
			if err := s.sendMail(ctx, parent.Email, msg); err != nil {
				s.Logger.Warn("visitor reply mail failed", "err", err)
				return
			}
			s.Logger.Info("visitor reply mailed", "comment", cm.ID)
			return
		}

		msg = mailer.CommentApproved(st["site.language"], site, title, cm.Body, link)
		msg = s.applyMailTpl(ctx, "approved", msg, map[string]string{
			"site": site, "title": title, "body": cm.Body, "link": link,
		})
		if err := s.sendMail(ctx, cm.Email, msg); err != nil {
			s.Logger.Warn("visitor approved mail failed", "err", err)
			return
		}
		s.Logger.Info("visitor approved mail sent", "comment", cm.ID)
	}()
}

// mediaVariants fills transient webp/thumb URLs for direct-uploaded objects.
func mediaVariants(cfg storage.Config, m *model.Media) {
	if m == nil || !cfg.Enabled() || !strings.HasPrefix(m.Path, strings.Trim(cfg.PathPrefix, "/")+"/") {
		return
	}
	m.WebPURL = cfg.PublicURL(m.Path + ".webp")
	m.ThumbURL = cfg.PublicURL(m.Path + ".thumb.jpg")
}

// postBaseURL joins a path with the configured site base.
func postBaseURL(base, p string) string {
	if base == "" {
		return p
	}
	u, err := url.Parse(base)
	if err != nil {
		return base + p
	}
	u.Path = strings.TrimRight(u.Path, "/") + p
	return u.String()
}
