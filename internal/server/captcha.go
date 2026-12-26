package server

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"
)

// captchaStore keeps short-lived arithmetic challenges in memory. It is
// deliberately small: a restart simply invalidates in-flight forms.
type captchaStore struct {
	mu    sync.Mutex
	items map[string]captchaEntry
}

type captchaEntry struct {
	answer  int
	text    string
	expires time.Time
}

func newCaptchaStore() *captchaStore {
	return &captchaStore{items: map[string]captchaEntry{}}
}

// Issue creates a new challenge and returns its id plus the human prompt.
func (c *captchaStore) Issue() (string, string) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	a := 2 + int(time.Now().UnixNano()%8)
	d := 1 + int(time.Now().UnixNano()/7%9)
	if a > d {
		a, d = d, a
	}
	if a == d {
		d++
	}
	op := "+"
	ans := a + d
	if time.Now().UnixNano()%2 == 0 {
		op = "−"
		ans = d - a
	}
	c.mu.Lock()
	if len(c.items) > 4096 {
		now := time.Now()
		for k, v := range c.items {
			if now.After(v.expires) {
				delete(c.items, k)
			}
		}
	}
	c.items[id] = captchaEntry{answer: ans, expires: time.Now().Add(10 * time.Minute)}
	c.mu.Unlock()
	q := strconv.Itoa(a) + " + " + strconv.Itoa(d) + " = ?"
	if op == "−" {
		q = strconv.Itoa(d) + " − " + strconv.Itoa(a) + " = ?"
	}
	return id, q
}

// Verify consumes the challenge and reports whether the answer matches.
func (c *captchaStore) Verify(id, answer string) bool {
	id = strings.TrimSpace(id)
	c.mu.Lock()
	e, ok := c.items[id]
	if ok {
		delete(c.items, id)
	}
	c.mu.Unlock()
	if !ok || time.Now().After(e.expires) {
		return false
	}
	if e.text != "" {
		return strings.EqualFold(strings.TrimSpace(answer), e.text)
	}
	n, err := strconv.Atoi(strings.TrimSpace(answer))
	if err != nil {
		return false
	}
	return n == e.answer
}

// IssueCode creates a character-based challenge (for the login image captcha).
func (c *captchaStore) IssueCode() (string, string) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	rb := make([]byte, 4)
	_, _ = rand.Read(rb)
	code := make([]byte, 4)
	for i, v := range rb {
		code[i] = alphabet[int(v)%len(alphabet)]
	}
	c.mu.Lock()
	if len(c.items) > 4096 {
		now := time.Now()
		for k, v := range c.items {
			if now.After(v.expires) {
				delete(c.items, k)
			}
		}
	}
	c.items[id] = captchaEntry{text: string(code), expires: time.Now().Add(10 * time.Minute)}
	c.mu.Unlock()
	return id, string(code)
}
