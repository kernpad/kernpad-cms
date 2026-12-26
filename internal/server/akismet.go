package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// akismetCheck asks Akismet whether a comment looks like spam. The caller treats
// errors as "not spam" so a network hiccup never drops a real comment.
func akismetCheck(ctx context.Context, key, site, ip, author, email, body, permalink, ua string) (bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return false, nil
	}
	if site == "" {
		site = "https://kernpad.local"
	}
	form := url.Values{}
	form.Set("blog", site)
	form.Set("user_ip", ip)
	form.Set("user_agent", ua)
	form.Set("comment_type", "comment")
	form.Set("comment_author", author)
	form.Set("comment_author_email", email)
	form.Set("comment_content", body)
	form.Set("permalink", permalink)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://"+key+".rest.akismet.com/1.1/comment-check", strings.NewReader(form.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Kernpad")
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("akismet status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32))
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(b)) == "true", nil
}
