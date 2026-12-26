package ai

import (
	"context"
	"strings"
	"testing"
)

func TestLocalAssistAllActions(t *testing.T) {
	c := Client{Model: LocalModel}
	content := "# 标题\n\n这是一段用于测试的正文。它包含**加粗**与[链接](https://example.com)。第二句话补充说明。"
	for _, action := range []Action{ActionSummary, ActionTitles, ActionContinue, ActionPolish, ActionSEODesc} {
		out, err := c.ChatTask(context.Background(), action, "测试标题", content)
		if err != nil || strings.TrimSpace(out) == "" {
			t.Fatalf("%s: out=%q err=%v", action, out, err)
		}
	}
	summary, _ := c.ChatTask(context.Background(), ActionSummary, "测试标题", content)
	if strings.Contains(summary, "**") || strings.Contains(summary, "https://") {
		t.Fatalf("summary should strip markdown: %q", summary)
	}
	if n := len([]rune(summary)); n > 120 {
		t.Fatalf("summary too long: %d", n)
	}
	seo, _ := c.ChatTask(context.Background(), ActionSEODesc, "测试标题", content)
	if n := len([]rune(seo)); n > 150 {
		t.Fatalf("seo too long: %d", n)
	}
	if _, err := LocalAssist("unknown", "", "x"); err == nil {
		t.Fatal("unknown action must fail")
	}
}
