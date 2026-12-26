package mailer

import (
	"strings"
	"testing"
)

func TestCommentApprovedEscapesAndLinks(t *testing.T) {
	m := CommentApproved("zh", "测试站", "标题", `<script>alert(1)</script> 正文`, "https://example.com/posts/x")
	if !strings.Contains(m.Subject, "已通过") {
		t.Fatalf("subject: %s", m.Subject)
	}
	if strings.Contains(m.HTML, "<script>") {
		t.Fatal("html body was not escaped")
	}
	if !strings.Contains(m.Text, "https://example.com/posts/x") {
		t.Fatal("plain text missing link")
	}
}

func TestCommentReplyNamesAuthor(t *testing.T) {
	m := CommentReply("zh", "测试站", "标题", "小林", "谢谢分享", "https://example.com/posts/x")
	if !strings.Contains(m.Subject, "小林") {
		t.Fatalf("subject: %s", m.Subject)
	}
	if !strings.Contains(m.Text, "谢谢分享") {
		t.Fatal("reply body missing")
	}
}
