package server

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"kernpad/internal/mailer"
	"kernpad/internal/model"
)

func (s *Server) baseURLFor(ctx context.Context) string {
	b := strings.TrimRight(s.Cfg.BaseURL, "/")
	if b == "" {
		b = strings.TrimRight(s.Store.Settings(ctx)["site.url"], "/")
	}
	return b
}

var mentionRE = regexp.MustCompile(`@([A-Za-z0-9_-]{2,32})`)

// afterCommentCreated runs the comment follow-ups that are independent of the
// moderation decision: @mention notifications and (for auto-approved threads)
// subscriber emails. It is safe to call in a goroutine.
func (s *Server) afterCommentCreated(ctx context.Context, c *model.Content, cm *model.Comment) {
	s.notifyMentions(ctx, c, cm)
	if cm.Status == "approved" {
		s.notifyCommentSubscribers(ctx, c, cm)
	}
}

// notifyMentions turns @username into a bell notification for internal users.
func (s *Server) notifyMentions(ctx context.Context, c *model.Content, cm *model.Comment) {
	matches := mentionRE.FindAllStringSubmatch(cm.Body, 10)
	if len(matches) == 0 {
		return
	}
	names := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, m := range matches {
		n := strings.ToLower(m[1])
		if seen[n] {
			continue
		}
		seen[n] = true
		names = append(names, n)
	}
	ids, err := s.Store.UserIDsByUsername(ctx, names)
	if err != nil || len(ids) == 0 {
		return
	}
	link := "/posts/" + c.Slug + "#comments"
	for _, id := range ids {
		_ = s.Store.AddNotification(ctx, id, "comment_mention",
			"有人在评论中提到了你", cm.Author+" 在《"+c.Title+"》的评论里 @ 了你", link)
	}
}

// notifyCommentSubscribers emails everyone who opted into "notify me" for this
// content item, except the person who just commented.
func (s *Server) notifyCommentSubscribers(ctx context.Context, c *model.Content, cm *model.Comment) {
	settings := s.Store.Settings(ctx)
	if settings["comments.subscribe"] != "1" {
		return
	}
	subs, err := s.Store.ListCommentSubscribers(ctx, c.ID)
	if err != nil || len(subs) == 0 {
		return
	}
	cfg := mailer.FromSettings(settings)
	if !cfg.Ready() {
		return
	}
	base := strings.TrimRight(s.baseURLFor(ctx), "/")
	link := base + "/posts/" + c.Slug + "#comments"
	excerpt := cm.Body
	if len([]rune(excerpt)) > 200 {
		excerpt = string([]rune(excerpt)[:200]) + "…"
	}
	text := fmt.Sprintf("《%s》有了新评论。\n\n%s：%s\n\n查看：%s", c.Title, cm.Author, excerpt, link)
	htmlBody := fmt.Sprintf(`<p>《%s》有了新评论。</p><blockquote><b>%s</b><br>%s</blockquote><p><a href="%s">在站点查看</a></p>`,
		html.EscapeString(c.Title), html.EscapeString(cm.Author), html.EscapeString(excerpt), html.EscapeString(link))
	sent := 0
	for _, sub := range subs {
		if strings.EqualFold(sub.Email, cm.Email) {
			continue
		}
		unsub := fmt.Sprintf(`<p style="color:#888;font-size:12px"><a href="%s">退订这类邮件</a></p>`,
			html.EscapeString(base+"/comment/unsubscribe?token="+sub.Token))
		msg := mailer.Message{
			Subject: "《" + c.Title + "》有新评论",
			Text:    text + "\n\n退订：" + base + "/comment/unsubscribe?token=" + sub.Token,
			HTML:    htmlBody + unsub,
		}
		if err := s.sendMail(ctx, sub.Email, msg); err == nil {
			sent++
		}
	}
	if sent > 0 {
		s.Logger.Info("comment subscribers mailed", "sent", sent, "content", c.ID)
	}
}

// handleCommentSubscribe stores an email for new-comment notifications.
func (s *Server) handleCommentSubscribe(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	contentID := strings.TrimSpace(r.FormValue("content_id"))
	email := strings.TrimSpace(r.FormValue("email"))
	c, err := s.Store.ContentByID(ctx, contentID)
	if err != nil || c.Status != model.ContentPublished {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !strings.Contains(email, "@") || len(email) > 160 {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=invalid#comments", http.StatusSeeOther)
		return
	}
	if _, err := s.Store.SubscribeComment(ctx, c.ID, email); err != nil {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=fail#comments", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/posts/"+c.Slug+"?comment=subscribed#comments", http.StatusSeeOther)
}

// handleCommentUnsubscribe removes a subscription by token.
func (s *Server) handleCommentUnsubscribe(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if token == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	if _, err := s.Store.UnsubscribeComment(ctx, token); err != nil {
		http.Error(w, "unsubscribe failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>已退订</title><body style="font-family:system-ui;max-width:560px;margin:80px auto;line-height:1.7"><h2>已退订</h2><p>你不会再收到这个页面的新评论邮件。</p><p><a href="/">返回首页</a></p>`)
}
