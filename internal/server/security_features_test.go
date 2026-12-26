package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRevisionMerge3WayAuto(t *testing.T) {
	merged, conflicts, auto := merge3Way("a\nb\nc", "a\nB\nc", "a\nb\nC")
	if !auto || len(conflicts) != 0 {
		t.Fatalf("expected clean merge, auto=%v conflicts=%d", auto, len(conflicts))
	}
	if merged != "a\nB\nC" {
		t.Fatalf("merged=%q", merged)
	}
}

func TestRevisionMerge3WayConflict(t *testing.T) {
	merged, conflicts, auto := merge3Way("x\ny", "x\nOURS", "x\nTHEIRS")
	if auto || len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, auto=%v conflicts=%d", auto, len(conflicts))
	}
	if !strings.Contains(merged, "<<<<<<< ours") || !strings.Contains(merged, ">>>>>>> theirs") {
		t.Fatalf("missing conflict markers: %q", merged)
	}
	if len(conflicts[0].Ours) != 1 || conflicts[0].Ours[0] != "OURS" {
		t.Fatalf("unexpected ours: %#v", conflicts[0].Ours)
	}
}

func TestWafSuspiciousRequest(t *testing.T) {
	r := httptest.NewRequest("GET", "/search?q=1%20union%20select%20password", nil)
	if !suspiciousRequest(r) {
		t.Fatal("expected SQL injection query to be suspicious")
	}
	ok := httptest.NewRequest("GET", "/themes/nova/assets/js/main.js?v=19", nil)
	if suspiciousRequest(ok) {
		t.Fatal("normal asset request flagged")
	}
	normal := httptest.NewRequest("GET", "/posts/hello-world", nil)
	if suspiciousRequest(normal) {
		t.Fatal("normal post request flagged")
	}
}

func TestThemeI18nAnalysis(t *testing.T) {
	content := "<p>{{ .T.published }}</p><!-- 中文注释 -->\n<p>中文硬编码</p><script>var a=\"中文\"</script>"
	rep := analyzeThemeTemplateText("templates/index.html", content)
	if rep.Count != 5 {
		t.Fatalf("expected 5 CJK visible chars, got %d (%#v)", rep.Count, rep.Lines)
	}
	if len(rep.Lines) != 1 || rep.Lines[0].Line != 2 {
		t.Fatalf("unexpected lines: %#v", rep.Lines)
	}
}

func TestThemeI18nClean(t *testing.T) {
	content := "<p>{{ .T.published }}</p>\n<script>var a=\"中文\"</script><!-- 中文注释 -->"
	rep := analyzeThemeTemplateText("templates/index.html", content)
	if rep.Count != 0 {
		t.Fatalf("expected no CJK in template expression/script/comment, got %d", rep.Count)
	}
}
