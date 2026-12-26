package markdown

import (
	"strings"
	"testing"
)

func TestFootnoteExtension(t *testing.T) {
	html := Render("正文[^1]\n\n[^1]: 脚注内容\n")
	if !strings.Contains(html, "fn:1") || !strings.Contains(html, "脚注内容") {
		t.Fatalf("footnote not rendered: %s", html)
	}
	if strings.Contains(html, "ZgotmplZ") {
		t.Fatalf("unsafe url leaked: %s", html)
	}
}

func TestTableExtension(t *testing.T) {
	html := Render("| a | b |\n|---|---|\n| 1 | 2 |\n")
	if !strings.Contains(html, "<table>") {
		t.Fatalf("table not rendered: %s", html)
	}
}
