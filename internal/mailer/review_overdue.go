package mailer

import (
	"fmt"
	"strings"
)

// OverdueItem is one review-queue entry past its SLA.
type OverdueItem struct {
	Title  string
	Author string
	Hours  int
}

// ReviewOverdue lists review-queue entries that have waited past the configured
// number of hours.
func ReviewOverdue(site string, items []OverdueItem, link string) Message {
	site = strings.TrimSpace(site)
	if site == "" {
		site = "Kernpad"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "有 %d 条内容超过审核时限仍待处理：\n\n", len(items))
	limit := len(items)
	if limit > 20 {
		limit = 20
	}
	for _, it := range items[:limit] {
		author := strings.TrimSpace(it.Author)
		if author == "" {
			author = "未知作者"
		}
		fmt.Fprintf(&b, "- 《%s》%s，已等待 %d 小时\n", strings.TrimSpace(it.Title), author, it.Hours)
	}
	if len(items) > limit {
		fmt.Fprintf(&b, "……另有 %d 条，请打开队列查看。\n", len(items)-limit)
	}
	subject := fmt.Sprintf("【%s】%d 条内容待审已超时", site, len(items))
	text := fmt.Sprintf("%s 的审核队列有 %d 条内容超过时限。\n\n%s\n\n打开审核队列：%s\n",
		site, len(items), b.String(), link)
	d := templateData{
		Site:      site,
		Preheader: fmt.Sprintf("%d 条内容待审已超时", len(items)),
		Title:     "审核队列有内容超时",
		Body:      b.String(),
		Meta:      "审核 · 超时提醒",
		Link:      link,
		LinkText:  "打开审核队列",
		Footer:    "这封邮件由 " + site + " 自动发送；调整阈值见后台设置 → 内容与评论。",
	}
	return Message{Subject: subject, Text: text, HTML: renderNotification(d)}
}
