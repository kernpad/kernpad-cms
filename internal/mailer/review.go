package mailer

import (
	"fmt"
	"strings"
)

// ReviewRequested tells an editor that a draft is waiting for approval.
func ReviewRequested(site, title, author, note, link string) Message {
	site = strings.TrimSpace(site)
	if site == "" {
		site = "Kernpad"
	}
	title = strings.TrimSpace(title)
	author = strings.TrimSpace(author)
	note = strings.TrimSpace(note)
	body := "《" + title + "》等待审核。"
	if author != "" {
		body += "提交人：" + author + "。"
	}
	if note != "" {
		body += "\n\n附言：" + note
	}
	subject := fmt.Sprintf("【%s】有内容待审核：%s", site, title)
	text := fmt.Sprintf("%s 有新的待审核内容。\n\n标题：%s\n提交人：%s\n\n%s\n\n前往审核：%s\n",
		site, title, author, note, link)
	d := templateData{
		Site:      site,
		Preheader: "《" + title + "》等待审核",
		Title:     "有内容待审核",
		Body:      body,
		Meta:      "内容 · " + title,
		Link:      link,
		LinkText:  "打开审核队列",
		Footer:    "这封邮件由 " + site + " 自动发送。",
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}

// ReviewRejected tells the author that their draft was sent back with a note.
func ReviewRejected(site, title, note, link string) Message {
	site = strings.TrimSpace(site)
	if site == "" {
		site = "Kernpad"
	}
	title = strings.TrimSpace(title)
	note = strings.TrimSpace(note)
	if note == "" {
		note = "请修改后重新提交审核。"
	}
	body := "《" + title + "》被驳回，已退回草稿。\n\n审核意见：" + note
	subject := fmt.Sprintf("【%s】内容被驳回：%s", site, title)
	text := fmt.Sprintf("%s 的《%s》被驳回。\n\n审核意见：%s\n\n继续修改：%s\n", site, title, note, link)
	d := templateData{
		Site:      site,
		Preheader: "《" + title + "》被驳回",
		Title:     "内容被驳回",
		Body:      body,
		Meta:      "内容 · " + title,
		Link:      link,
		LinkText:  "打开编辑器",
		Footer:    "这封邮件由 " + site + " 自动发送。",
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}
