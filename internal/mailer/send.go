package mailer

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

// BuildMIME assembles a multipart/alternative message with plain text and HTML
// bodies. Exported for tests; Send uses it internally.
func BuildMIME(c Config, to string, m Message) ([]byte, error) {
	if !c.Ready() {
		return nil, errors.New("邮件服务未配置或未启用")
	}
	if strings.ContainsAny(to, "\r\n") || strings.ContainsAny(m.Subject, "\r\n") {
		return nil, errors.New("收件人或标题包含非法字符")
	}
	boundary := fmt.Sprintf("kp-%d", time.Now().UnixNano())
	domain := "localhost"
	if i := strings.LastIndex(c.From, "@"); i >= 0 && i+1 < len(c.From) {
		domain = strings.TrimRight(strings.TrimSpace(c.From[i+1:]), ">")
	}
	messageID := fmt.Sprintf("<kp-%d@%s>", time.Now().UnixNano(), domain)
	date := time.Now().Format(time.RFC1123Z)
	var b strings.Builder
	writeHeader := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	writeHeader("From", c.From)
	writeHeader("To", to)
	writeHeader("Subject", mimeEncode(m.Subject))
	writeHeader("Date", date)
	writeHeader("Message-ID", messageID)
	writeHeader("MIME-Version", "1.0")
	writeHeader("Content-Type", "multipart/alternative; boundary=\""+boundary+"\"")
	headerBlock := b.String()
	b.WriteString("\r\n")

	part := func(contentType, body string) {
		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + contentType + "; charset=UTF-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(wrapBase64(body))
		b.WriteString("\r\n")
	}
	part("text/plain", m.Text)
	if strings.TrimSpace(m.HTML) != "" {
		part("text/html", m.HTML)
	}
	b.WriteString("--" + boundary + "--\r\n")
	if strings.TrimSpace(c.DKIMPrivateKey) != "" && c.DKIMDomain != "" && c.DKIMSelector != "" {
		sig, err := dkimSign(c, date, messageID, headerBlock, b.String())
		if err != nil {
			return nil, err
		}
		return []byte(sig + headerBlock + "\r\n" + b.String()[len(headerBlock)+2:]), nil
	}
	return []byte(b.String()), nil
}

// dkimSign builds a relaxed/relaxed RSA-SHA256 DKIM-Signature header.
func dkimSign(c Config, date, messageID, headers, whole string) (string, error) {
	block, _ := pem.Decode([]byte(c.DKIMPrivateKey))
	if block == nil {
		return "", errors.New("DKIM 私钥格式无效")
	}
	var priv *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		priv = k
	} else if k8, err8 := x509.ParsePKCS8PrivateKey(block.Bytes); err8 == nil {
		rk, ok := k8.(*rsa.PrivateKey)
		if !ok {
			return "", errors.New("DKIM 私钥不是 RSA 密钥")
		}
		priv = rk
	} else {
		return "", fmt.Errorf("DKIM 私钥解析失败: %v", err)
	}
	body := canonicalBodyDKIM(whole[len(headers)+2:])
	bh := sha256.Sum256([]byte(body))
	bhB64 := base64.StdEncoding.EncodeToString(bh[:])
	hdrs := []string{"from", "to", "subject", "date", "message-id", "mime-version", "content-type"}
	var canon strings.Builder
	lines := strings.Split(headers, "\r\n")
	vals := map[string]string{}
	for _, ln := range lines {
		ln = strings.TrimRight(ln, " ")
		if i := strings.Index(ln, ":"); i > 0 {
			vals[strings.ToLower(strings.TrimSpace(ln[:i]))] = strings.Join(strings.Fields(ln[i+1:]), " ")
		}
	}
	for _, h := range hdrs {
		canon.WriteString(h + ":" + vals[h] + "\r\n")
	}
	ds := fmt.Sprintf("v=1; a=rsa-sha256; c=relaxed/relaxed; d=%s; s=%s; t=%d; h=%s; bh=%s; b=",
		c.DKIMDomain, c.DKIMSelector, time.Now().Unix(), strings.Join(hdrs, ":"), bhB64)
	canon.WriteString("dkim-signature:" + strings.Join(strings.Fields(ds), " "))
	digest := sha256.Sum256([]byte(canon.String()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("DKIM 签名失败: %v", err)
	}
	return "DKIM-Signature: " + strings.Join(strings.Fields(ds), " ") + base64.StdEncoding.EncodeToString(sig) + "\r\n", nil
}

func canonicalBodyDKIM(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(body, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return "\r\n"
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}

// wrapBase64 encodes body and wraps it at 76 characters per RFC 2045.
func wrapBase64(body string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76])
		b.WriteString("\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	return b.String()
}

// SendMessage delivers a rendered message (text + optional HTML).
func SendMessage(c Config, to string, m Message) error {
	msg, err := BuildMIME(c, to, m)
	if err != nil {
		return err
	}
	return deliver(c, to, msg)
}
