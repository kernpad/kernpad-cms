package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// fakeSMTP accepts exactly one message and returns it on the channel.
func fakeSMTP(t *testing.T) (addr string, port string, got <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	ch := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 test ESMTP\r\n"))
		sc := bufio.NewScanner(conn)
		inData := false
		var body strings.Builder
		for sc.Scan() {
			line := sc.Text()
			if inData {
				if line == "." {
					inData = false
					_, _ = conn.Write([]byte("250 ok\r\n"))
					ch <- body.String()
					continue
				}
				body.WriteString(line + "\n")
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				_, _ = conn.Write([]byte("250-test\r\n250 OK\r\n"))
			case strings.HasPrefix(upper, "MAIL FROM"), strings.HasPrefix(upper, "RCPT TO"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(upper, "DATA"):
				inData = true
				_, _ = conn.Write([]byte("354 go ahead\r\n"))
			case strings.HasPrefix(upper, "QUIT"):
				_, _ = conn.Write([]byte("221 bye\r\n"))
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()
	host, p, _ := net.SplitHostPort(ln.Addr().String())
	return host, p, ch
}

// parseMail decodes headers and any base64/quoted-printable body for assertions.
func parseMail(t *testing.T, raw string) (subject, body string) {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(msg.Body)
	body = decodeAnyBody(b, msg.Header.Get("Content-Transfer-Encoding"), msg.Header.Get("Content-Type"))
	return subject, body
}

func decodeAnyBody(b []byte, cte, contentType string) string {
	cte = strings.ToLower(strings.TrimSpace(cte))
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "multipart/") {
		// Print every part after decoding, so assertions can look at the HTML.
		var out strings.Builder
		boundary := ""
		if _, params, err := mime.ParseMediaType(contentType); err == nil {
			boundary = params["boundary"]
		}
		for _, part := range strings.Split(string(b), "--"+boundary) {
			if strings.TrimSpace(part) == "" || strings.HasPrefix(part, "--") {
				continue
			}
			sub := strings.NewReader(strings.TrimLeft(part, "\r\n"))
			m, err := mail.ReadMessage(sub)
			if err != nil {
				continue
			}
			pb, _ := io.ReadAll(m.Body)
			out.WriteString(decodeAnyBody(pb, m.Header.Get("Content-Transfer-Encoding"), m.Header.Get("Content-Type")))
			out.WriteString("\n")
		}
		return out.String()
	}
	if cte == "base64" {
		d, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(b)), ""))
		if err == nil {
			return decodeAnyBody(d, "", contentType)
		}
	}
	if cte == "quoted-printable" {
		d, _ := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(b)))
		return string(d)
	}
	return string(b)
}

func seedPost(t *testing.T, s *Server) *model.Content {
	t.Helper()
	u := &model.User{Username: "tester", Email: "tester@test.local", Role: "owner", Status: "active"}
	if err := s.Store.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	c := &model.Content{Type: "post", Title: "测试文章", Slug: "visitor-mail", Status: "published", ContentRaw: "正文", AuthorID: u.ID}
	if err := s.Store.CreateContent(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func newMailTestServer(t *testing.T) *Server {
	t.Helper()
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "mail.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	st := store.New(database)
	return &Server{
		Cfg:    &config.Config{BaseURL: "http://example.test"},
		Store:  st,
		Logger: slog.Default(),
	}
}

func TestApprovedCommentNotifiesVisitor(t *testing.T) {
	host, port, got := fakeSMTP(t)
	s := newMailTestServer(t)
	ctx := context.Background()
	_ = s.Store.SetSettings(ctx, map[string]string{
		"mail.enabled": "1", "mail.host": host, "mail.port": port,
		"mail.from": "noreply@test.local", "mail.tls": "", "comments.visitor_mail": "1",
	})
	post := seedPost(t, s)
	cm := &model.Comment{ContentID: post.ID, Author: "访客", Email: "visitor@test.local", Body: "写得真好", Status: "approved"}
	if err := s.Store.CreateComment(ctx, cm); err != nil {
		t.Fatal(err)
	}
	s.notifyVisitorComment(cm.ID)
	select {
	case raw := <-got:
		sub, body := parseMail(t, raw)
		if !strings.Contains(sub, "已通过") {
			t.Fatalf("subject: %s", sub)
		}
		if !strings.Contains(body, "写得真好") {
			t.Fatalf("body missing comment: %.200s", body)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no mail delivered")
	}
}

func TestReplyNotifiesParentAuthor(t *testing.T) {
	host, port, got := fakeSMTP(t)
	s := newMailTestServer(t)
	ctx := context.Background()
	_ = s.Store.SetSettings(ctx, map[string]string{
		"mail.enabled": "1", "mail.host": host, "mail.port": port,
		"mail.from": "noreply@test.local", "mail.tls": "", "comments.visitor_mail": "1",
	})
	post := seedPost(t, s)
	parent := &model.Comment{ContentID: post.ID, Author: "小林", Email: "parent@test.local", Body: "原文", Status: "approved"}
	if err := s.Store.CreateComment(ctx, parent); err != nil {
		t.Fatal(err)
	}
	reply := &model.Comment{ContentID: post.ID, ParentID: parent.ID, Author: "阿岚", Email: "reply@test.local", Body: "谢谢", Status: "approved"}
	if err := s.Store.CreateComment(ctx, reply); err != nil {
		t.Fatal(err)
	}
	s.notifyVisitorComment(reply.ID)
	select {
	case raw := <-got:
		sub, body := parseMail(t, raw)
		if !strings.Contains(sub, "回复了你的评论") {
			t.Fatalf("subject: %s", sub)
		}
		if !strings.Contains(body, "谢谢") {
			t.Fatalf("body missing reply: %.200s", body)
		}
		_ = fmt.Sprint(body)
	case <-time.After(8 * time.Second):
		t.Fatal("no mail delivered")
	}
}
