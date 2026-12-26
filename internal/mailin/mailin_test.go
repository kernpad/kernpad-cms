package mailin

import (
	"strings"
	"testing"
)

func TestExtractTextPlain(t *testing.T) {
	raw := []byte("Subject: hi\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello 世界\r\n")
	got := ExtractText(raw)
	if !strings.Contains(got, "hello 世界") {
		t.Fatalf("plain body not extracted: %q", got)
	}
}

func TestExtractTextMultipart(t *testing.T) {
	raw := []byte("MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=BOUND\r\n\r\n" +
		"--BOUND\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nfirst part\r\n" +
		"--BOUND\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>second</p>\r\n--BOUND--\r\n")
	got := ExtractText(raw)
	if !strings.Contains(got, "first part") {
		t.Fatalf("multipart text/plain not chosen: %q", got)
	}
	if strings.Contains(got, "<p>") {
		t.Fatalf("html part leaked: %q", got)
	}
}
