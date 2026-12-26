// Package mailer sends transactional email through SMTP using the settings
// stored in the database (mail.host, mail.port, mail.username, mail.password,
// mail.from, mail.tls). Delivery failures are returned to the caller; callers
// must never leak them to the public.
package mailer

import (
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/smtp"
	"strings"
	"time"
)

type Config struct {
	Enabled        bool
	Host           string
	Port           string
	Username       string
	Password       string
	From           string
	TLS            string // "starttls" (default), "tls" or "none"
	DKIMDomain     string
	DKIMSelector   string
	DKIMPrivateKey string
}

// FromSettings builds a Config from the site settings map.
func FromSettings(st map[string]string) Config {
	return Config{
		Enabled:        st["mail.enabled"] == "1",
		Host:           strings.TrimSpace(st["mail.host"]),
		Port:           strings.TrimSpace(st["mail.port"]),
		Username:       strings.TrimSpace(st["mail.username"]),
		Password:       st["mail.password"],
		From:           strings.TrimSpace(st["mail.from"]),
		TLS:            strings.ToLower(strings.TrimSpace(st["mail.tls"])),
		DKIMDomain:     strings.TrimSpace(st["mail.dkim_domain"]),
		DKIMSelector:   strings.TrimSpace(st["mail.dkim_selector"]),
		DKIMPrivateKey: st["mail.dkim_private_key"],
	}
}

// Ready reports whether the minimum settings are present.
func (c Config) Ready() bool {
	return c.Enabled && c.Host != "" && c.From != ""
}

func (c Config) addr() string {
	port := c.Port
	if port == "" {
		port = "587"
	}
	return net.JoinHostPort(c.Host, port)
}

// Send delivers a plain-text message (kept for callers that do not need HTML).
func Send(c Config, to, subject, body string) error {
	return SendMessage(c, to, Message{Subject: subject, Text: body})
}

// deliver hands the assembled MIME bytes to the SMTP server.
func deliver(c Config, to string, msg []byte) error {
	if c.TLS == "tls" {
		return sendImplicitTLS(c, to, msg)
	}
	var auth smtp.Auth
	if c.Username != "" {
		auth = smtp.PlainAuth("", c.Username, c.Password, c.Host)
	}
	return smtp.SendMail(c.addr(), auth, c.From, []string{to}, msg)
}

func sendImplicitTLS(c Config, to string, msg []byte) error {
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, "tcp", c.addr(), &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return err
	}
	defer conn.Close()
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if c.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// mimeEncode keeps ASCII subjects untouched and RFC 2047 encodes the rest.
func mimeEncode(s string) string {
	ascii := true
	for _, r := range s {
		if r > 127 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
}
