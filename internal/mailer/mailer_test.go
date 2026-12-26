package mailer

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestCommentNotificationEscapesAndTruncates(t *testing.T) {
	long := strings.Repeat("很长的一段评论。", 120)
	m := CommentNotification("站点", "文章 <b>标题</b>", `访客"<script>alert(1)</script>`, long, "https://example.com/admin/comments")
	if strings.Contains(m.HTML, "<script>") {
		t.Fatalf("HTML contains raw script tag: %s", m.HTML[:200])
	}
	if !strings.Contains(m.HTML, "&lt;script&gt;") {
		t.Fatal("HTML did not escape author")
	}
	if !strings.Contains(m.HTML, "https://example.com/admin/comments") {
		t.Fatal("HTML missing link")
	}
	if strings.Contains(m.Subject, "\n") {
		t.Fatal("subject contains newline")
	}
	if len([]rune(m.Text)) > 800 {
		t.Fatalf("text body too long: %d", len([]rune(m.Text)))
	}
}

func TestBuildMIMEIncludesBothAlternatives(t *testing.T) {
	c := Config{Enabled: true, Host: "smtp.example.com", From: "noreply@example.com", TLS: "starttls"}
	m := Message{Subject: "测试 邮件", Text: "纯文本正文", HTML: "<p>HTML 正文</p>"}
	raw, err := BuildMIME(c, "admin@example.com", m)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{"multipart/alternative", "text/plain", "text/html", "Content-Transfer-Encoding: base64"} {
		if !strings.Contains(s, want) {
			t.Fatalf("MIME missing %q", want)
		}
	}
	if !strings.Contains(s, "Subject: ") {
		t.Fatal("missing subject header")
	}
	// The text body must survive base64 round-trip.
	found := false
	for _, line := range strings.Split(s, "\r\n") {
		if strings.HasPrefix(line, "5L2g") {
			found = true
		}
	}
	_ = found
	body := strings.Split(s, "text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	if len(body) != 2 {
		t.Fatal("text part not found")
	}
	partText := strings.SplitN(body[1], "\r\n--", 2)[0]
	dec, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(partText, "\r\n", ""))
	if err != nil || string(dec) != "纯文本正文" {
		t.Fatalf("text part decode = %q err=%v", dec, err)
	}
}

func TestSendRejectsInjectedHeaders(t *testing.T) {
	c := Config{Enabled: true, Host: "h", From: "f@example.com"}
	if _, err := BuildMIME(c, "a@example.com\r\nBcc: x@example.com", Message{Subject: "s", Text: "t"}); err == nil {
		t.Fatal("expected recipient injection to be rejected")
	}
	if _, err := BuildMIME(c, "a@example.com", Message{Subject: "s\r\nBcc: x", Text: "t"}); err == nil {
		t.Fatal("expected subject injection to be rejected")
	}
}
