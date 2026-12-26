// Package mailin polls an IMAP inbox and turns unseen mail into draft posts.
package mailin

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"mime"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/mail"
)

// Config describes one IMAP mailbox.
type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	Mailbox  string
	TLS      bool
}

// Message is one decoded inbound mail.
type Message struct {
	MessageID string
	Subject   string
	From      string
	Text      string
	Seq       uint32
	Raw       []byte
}

func (c Config) addr() string {
	port := c.Port
	if port == 0 {
		if c.TLS {
			port = 993
		} else {
			port = 143
		}
	}
	return net.JoinHostPort(c.Host, strconv.Itoa(port))
}

func (c Config) mailbox() string {
	if strings.TrimSpace(c.Mailbox) == "" {
		return "INBOX"
	}
	return c.Mailbox
}

func (c Config) dial(ctx context.Context) (*client.Client, error) {
	if c.Host == "" || c.Username == "" {
		return nil, fmt.Errorf("IMAP 未配置")
	}
	var cl *client.Client
	var err error
	if c.TLS {
		cl, err = client.DialTLS(c.addr(), &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12})
	} else {
		cl, err = client.Dial(c.addr())
		if err == nil {
			if ok, _ := cl.SupportStartTLS(); ok {
				err = cl.StartTLS(&tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12})
			}
		}
	}
	if err != nil {
		return nil, err
	}
	cl.Timeout = 20 * time.Second
	done := make(chan error, 1)
	go func() { done <- cl.Login(c.Username, c.Password) }()
	select {
	case <-ctx.Done():
		_ = cl.Logout()
		return nil, ctx.Err()
	case err := <-done:
		if err != nil {
			_ = cl.Logout()
			return nil, err
		}
	}
	cl.Timeout = 30 * time.Second
	return cl, nil
}

// TestConnection logs in and returns the unseen count; it never consumes mail.
func TestConnection(ctx context.Context, c Config) (int, error) {
	cl, err := c.dial(ctx)
	if err != nil {
		return 0, err
	}
	defer cl.Logout()
	if _, err := cl.Select(c.mailbox(), true); err != nil {
		return 0, err
	}
	criteria := imap.NewSearchCriteria()
	criteria.WithoutFlags = []string{imap.SeenFlag}
	ids, err := cl.Search(criteria)
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

// FetchUnseen returns decoded unseen messages. It does not mark them seen;
// the caller acknowledges each message with MarkSeen after storing it.
func FetchUnseen(ctx context.Context, c Config, limit int) ([]Message, error) {
	cl, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer cl.Logout()
	if _, err := cl.Select(c.mailbox(), false); err != nil {
		return nil, err
	}
	criteria := imap.NewSearchCriteria()
	criteria.WithoutFlags = []string{imap.SeenFlag}
	ids, err := cl.Search(criteria)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]Message, 0, len(ids))
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchEnvelope, section.FetchItem()}
	for _, id := range ids {
		set := new(imap.SeqSet)
		set.AddNum(id)
		ch := make(chan *imap.Message)
		errc := make(chan error, 1)
		go func() {
			errc <- cl.Fetch(set, items, ch)
			close(ch)
		}()
		for msg := range ch {
			m := Message{Seq: msg.SeqNum}
			if msg.Envelope != nil {
				m.Subject = decodeHeader(msg.Envelope.Subject)
				if len(msg.Envelope.From) > 0 {
					m.From = msg.Envelope.From[0].Address()
				}
				m.MessageID = msg.Envelope.MessageId
			}
			if r := msg.GetBody(section); r != nil {
				raw, _ := io.ReadAll(io.LimitReader(r, 2<<20))
				m.Text = ExtractText(raw)
				m.Raw = raw
			}
			if strings.TrimSpace(m.MessageID) == "" {
				m.MessageID = fmt.Sprintf("%d-%d@local", time.Now().Unix(), msg.SeqNum)
			}
			out = append(out, m)
		}
		if err := <-errc; err != nil {
			return out, err
		}
	}
	return out, nil
}

// MarkSeen flags the given sequence numbers as seen.
func MarkSeen(ctx context.Context, c Config, seqs []uint32) error {
	if len(seqs) == 0 {
		return nil
	}
	cl, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer cl.Logout()
	if _, err := cl.Select(c.mailbox(), false); err != nil {
		return err
	}
	set := new(imap.SeqSet)
	for _, seq := range seqs {
		set.AddNum(seq)
	}
	return cl.Store(set, imap.AddFlags, []interface{}{imap.SeenFlag}, nil)
}

// ExtractText returns the first text/plain part, falling back to the raw body.
func ExtractText(raw []byte) string {
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		if mt, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type")); mt == "text/plain" {
			b, _ := io.ReadAll(io.LimitReader(p.Body, 1<<20))
			return strings.TrimSpace(string(b))
		}
	}
	return strings.TrimSpace(string(raw))
}

func decodeHeader(s string) string {
	if s == "" {
		return ""
	}
	if v, err := new(mime.WordDecoder).DecodeHeader(s); err == nil {
		return v
	}
	return s
}

var (
	bounceRecipientRE  = regexp.MustCompile(`(?i)(?:final|original)-recipient:\s*(?:rfc822;)?\s*<?([A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,})>?`)
	failedRecipientsRE = regexp.MustCompile(`(?i)x-failed-recipients:\s*([^\r\n]+)`)
	emailAddressRE     = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
)

// IsBounce reports whether a raw message looks like a delivery status
// notification (DSN) or a hard-bounce notice that a mail server sent back.
func IsBounce(raw []byte) bool {
	head := raw
	if len(head) > 64<<10 {
		head = head[:64<<10]
	}
	s := strings.ToLower(string(head))
	if strings.Contains(s, "multipart/report") && strings.Contains(s, "delivery-status") {
		return true
	}
	for _, marker := range []string{
		"final-recipient:", "original-recipient:", "x-failed-recipients:",
		"delivery status notification", "undelivered mail", "mail delivery failed",
		"delivery has failed", "returned mail",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}

// BounceRecipients extracts the failed recipient addresses from a DSN/bounce
// message. Addresses are lower-cased and de-duplicated.
func BounceRecipients(raw []byte) []string {
	seen := map[string]bool{}
	var out []string
	add := func(addr string) {
		addr = strings.ToLower(strings.TrimSpace(addr))
		if addr == "" || seen[addr] {
			return
		}
		seen[addr] = true
		out = append(out, addr)
	}
	for _, m := range bounceRecipientRE.FindAllStringSubmatch(string(raw), -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range failedRecipientsRE.FindAllStringSubmatch(string(raw), -1) {
		if len(m) < 2 {
			continue
		}
		for _, addr := range emailAddressRE.FindAllString(m[1], -1) {
			add(addr)
		}
	}
	return out
}
