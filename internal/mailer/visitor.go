package mailer

import (
	"fmt"
	"strings"
)

// clampBody keeps visitor-facing quotes short and predictable.
func clampBody(body string, max int) string {
	body = strings.TrimSpace(body)
	if max <= 0 {
		return body
	}
	if len([]rune(body)) > max {
		return string([]rune(body)[:max]) + "…"
	}
	return body
}

func visitorSite(site string) string {
	site = strings.TrimSpace(site)
	if site == "" {
		return "Kernpad"
	}
	return site
}

// tr picks the English or Chinese variant; anything other than "en*" is Chinese.
func tr(lang, zh, en string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return en
	}
	return zh
}

// CommentApproved tells a visitor that their comment passed moderation.
func CommentApproved(lang, site, pageTitle, body, link string) Message {
	site = visitorSite(site)
	pageTitle = strings.TrimSpace(pageTitle)
	body = clampBody(body, 300)
	subject := tr(lang, fmt.Sprintf("【%s】你的评论已通过审核", site), fmt.Sprintf("[%s] Your comment is live", site))
	text := tr(lang, fmt.Sprintf(`你好，

你在 %s%s 的评论已通过审核。

你的评论：
%s

查看页面：%s
`, site, pageSuffix(lang, pageTitle), body, link), fmt.Sprintf(`Hi,

Your comment on %s%s has been approved.

Your comment:
%s

View page: %s
`, site, pageSuffix(lang, pageTitle), body, link))

	meta := tr(lang, "文章 · ", "Post · ") + pageTitle
	if pageTitle == "" {
		meta = tr(lang, "站点留言", "Site comment")
	}
	d := templateData{
		Site:      site,
		Preheader: tr(lang, "你的评论已经公开显示", "Your comment is now public"),
		Title:     tr(lang, "评论已通过", "Comment approved"),
		Body:      body,
		Meta:      meta,
		Link:      link,
		LinkText:  tr(lang, "打开页面", "Open page"),
		Footer:    tr(lang, "这封邮件由 ", "Sent automatically by ") + site + tr(lang, " 自动发送。如果没有印象，可以直接忽略。", ". If this was not you, you can ignore it."),
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}

// CommentReply tells the parent author that someone replied to them.
func CommentReply(lang, site, pageTitle, replyAuthor, replyBody, link string) Message {
	site = visitorSite(site)
	pageTitle = strings.TrimSpace(pageTitle)
	replyAuthor = strings.TrimSpace(replyAuthor)
	if replyAuthor == "" {
		replyAuthor = tr(lang, "有人", "Someone")
	}
	replyBody = clampBody(replyBody, 300)
	subject := tr(lang, fmt.Sprintf("【%s】%s 回复了你的评论", site, replyAuthor), fmt.Sprintf("[%s] %s replied to you", site, replyAuthor))
	text := tr(lang, fmt.Sprintf(`你好，

%s 在 %s%s 回复了你。

回复内容：
%s

查看页面：%s
`, replyAuthor, site, pageSuffix(lang, pageTitle), replyBody, link), fmt.Sprintf(`Hi,

%s replied to your comment on %s%s.

Reply:
%s

View page: %s
`, replyAuthor, site, pageSuffix(lang, pageTitle), replyBody, link))

	meta := tr(lang, "文章 · ", "Post · ") + pageTitle
	if pageTitle == "" {
		meta = tr(lang, "站点留言", "Site comment")
	}
	d := templateData{
		Site:      site,
		Preheader: tr(lang, replyAuthor+" 回复了你的评论", replyAuthor+" replied to you"),
		Title:     tr(lang, "收到一条回复", "New reply"),
		Body:      replyBody,
		Meta:      meta + "　·　" + replyAuthor,
		Link:      link,
		LinkText:  tr(lang, "查看回复", "View reply"),
		Footer:    tr(lang, "这封邮件由 ", "Sent automatically by ") + site + tr(lang, " 自动发送。回复请回到页面评论区。", ". Reply on the page."),
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}

func pageSuffix(lang, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return ` "` + title + `"`
	}
	return "《" + title + "》"
}
