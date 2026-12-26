package mailer

import (
	"fmt"
	"html"
	"strings"
)

// Message is a rendered transactional email with both plain text and HTML
// alternatives. Callers build it with the helpers below so branding, escaping
// and truncation stay consistent across notifications.
type Message struct {
	Subject string
	Text    string
	HTML    string
}

const brandColor = "#4f46e5"

// templateData is shared by the HTML layouts.
type templateData struct {
	Site      string
	Preheader string
	Title     string
	Body      string
	Meta      string
	Link      string
	LinkText  string
	Footer    string
}

// CommentNotification renders the "new comment awaiting moderation" email.
func CommentNotification(site, pageTitle, author, body, link string) Message {
	site = strings.TrimSpace(site)
	if site == "" {
		site = "Kernpad"
	}
	pageTitle = strings.TrimSpace(pageTitle)
	author = strings.TrimSpace(author)
	body = strings.TrimSpace(body)
	if len([]rune(body)) > 500 {
		body = string([]rune(body)[:500]) + "…"
	}
	subject := fmt.Sprintf("【%s】有新的评论待审核", site)
	text := fmt.Sprintf(`%s 收到了新评论。

文章：%s
访客：%s

%s

前往审核：%s
`, site, pageTitle, author, body, link)

	title := "新评论待审核"
	meta := "文章 · " + pageTitle
	if pageTitle == "" {
		meta = "站点留言"
	}
	d := templateData{
		Site:      site,
		Preheader: "来自 " + author + " 的评论正在等待审核",
		Title:     title,
		Body:      body,
		Meta:      meta + "　·　" + author,
		Link:      link,
		LinkText:  "打开后台审核",
		Footer:    "这封邮件由 " + site + " 自动发送，回复请直接到后台处理。",
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}

// TestEmail renders a connectivity check email.
func TestEmail(site, link string) Message {
	site = strings.TrimSpace(site)
	if site == "" {
		site = "Kernpad"
	}
	subject := fmt.Sprintf("【%s】测试邮件", site)
	text := fmt.Sprintf("这是一封来自 %s 的测试邮件。\n\n如果你收到它，说明 SMTP 配置可用。\n\n后台：%s\n", site, link)
	d := templateData{
		Site:      site,
		Preheader: "SMTP 配置检查",
		Title:     "邮件通道正常",
		Body:      "这是一封测试邮件。你能看到它，说明发信服务器、账号与 TLS 设置都已经打通。",
		Meta:      "由后台「设置 → 通知与邮件」触发",
		Link:      link,
		LinkText:  "返回后台",
		Footer:    "如果这不是你发起的操作，请检查 SMTP 账号是否泄露。",
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}

// renderNotification produces the shared branded HTML shell. All dynamic
// values are escaped here; callers must pass raw text.
func renderNotification(d templateData) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width,initial-scale=1">`)
	b.WriteString(`<title>` + html.EscapeString(d.Title) + `</title></head>`)
	b.WriteString(`<body style="margin:0;padding:0;background:#f4f5fa;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;color:#1f2333;">`)
	b.WriteString(`<div style="display:none;max-height:0;overflow:hidden;opacity:0;">` + html.EscapeString(d.Preheader) + `</div>`)
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f5fa;padding:28px 12px;"><tr><td align="center">`)
	b.WriteString(`<table role="presentation" width="560" cellpadding="0" cellspacing="0" style="max-width:560px;width:100%;background:#ffffff;border-radius:16px;border:1px solid #e6e8f4;overflow:hidden;">`)
	b.WriteString(`<tr><td style="padding:22px 28px;border-bottom:1px solid #eef0f8;background:linear-gradient(120deg,#f6f4ff,#ffffff);">`)
	b.WriteString(`<div style="font-size:15px;font-weight:700;letter-spacing:.2px;color:#2b2350;">` + html.EscapeString(d.Site) + `</div>`)
	b.WriteString(`<div style="margin-top:2px;font-size:12px;color:#7a7f99;">内容工作台 · 通知</div></td></tr>`)
	b.WriteString(`<tr><td style="padding:28px;">`)
	b.WriteString(`<div style="font-size:20px;font-weight:700;line-height:1.4;color:#171a2b;">` + html.EscapeString(d.Title) + `</div>`)
	if d.Meta != "" {
		b.WriteString(`<div style="margin-top:8px;font-size:12.5px;color:#7a7f99;">` + html.EscapeString(d.Meta) + `</div>`)
	}
	if d.Body != "" {
		b.WriteString(`<div style="margin-top:18px;padding:16px 18px;background:#f8f8fd;border-left:3px solid ` + brandColor + `;border-radius:8px;font-size:14px;line-height:1.75;color:#33384f;white-space:pre-wrap;">` + html.EscapeString(d.Body) + `</div>`)
	}
	if d.Link != "" {
		b.WriteString(`<div style="margin-top:22px;"><a href="` + html.EscapeString(d.Link) + `" style="display:inline-block;background:` + brandColor + `;color:#fff;text-decoration:none;padding:11px 22px;border-radius:999px;font-size:14px;font-weight:600;">` + html.EscapeString(d.LinkText) + `</a></div>`)
		b.WriteString(`<div style="margin-top:12px;font-size:12px;color:#9aa0b8;word-break:break-all;">` + html.EscapeString(d.Link) + `</div>`)
	}
	b.WriteString(`</td></tr>`)
	b.WriteString(`<tr><td style="padding:16px 28px 24px;border-top:1px solid #eef0f8;font-size:12px;color:#9aa0b8;line-height:1.6;">` + html.EscapeString(d.Footer) + `</td></tr>`)
	b.WriteString(`</table></td></tr></table></body></html>`)
	return b.String()
}
