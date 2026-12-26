package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kernpad/internal/mailer"
	"kernpad/internal/model"
	"kernpad/internal/store"
	"kernpad/internal/textseg"
)

// broadcastNewsletter sends a newsletter to the requested reader segment.
func (s *Server) broadcastNewsletter(ctx context.Context, subject, content, segment string) (int, int, error) {
	cfg := mailer.FromSettings(s.Store.Settings(ctx))
	if !cfg.Enabled {
		return 0, 0, fmt.Errorf("smtp_disabled")
	}
	subs, err := s.Store.NewsletterRecipients(ctx, segment)
	if err != nil {
		return 0, 0, err
	}
	sent := 0
	base := strings.TrimRight(s.baseURLFor(ctx), "/")
	for _, sub := range subs {
		body := content + "\n\n---\n退订：" + base + "/api/v1/newsletter/unsubscribe?token=" + sub.Token
		htmlBody := "<p>" + strings.ReplaceAll(html.EscapeString(body), "\n", "<br>") + "</p>"
		err := s.sendMail(ctx, sub.Email, mailer.Message{Subject: subject, Text: body, HTML: htmlBody})
		if err == nil {
			sent++
		}
	}
	return sent, len(subs), nil
}

func (s *Server) siteTitle(ctx context.Context) string {
	if t := strings.TrimSpace(s.Store.Settings(ctx)["site.title"]); t != "" {
		return t
	}
	return "Kernpad"
}

// executeNewsletterJob runs a scheduled newsletter broadcast.
func (s *Server) executeNewsletterJob(ctx context.Context, j model.Job) error {
	var p struct {
		Subject string `json:"subject"`
		Content string `json:"content"`
		Segment string `json:"segment"`
	}
	if err := json.Unmarshal([]byte(j.Payload), &p); err != nil {
		return err
	}
	sent, total, err := s.broadcastNewsletter(ctx, p.Subject, p.Content, p.Segment)
	if err != nil {
		return err
	}
	s.Logger.Info("newsletter.broadcast done", "sent", sent, "total", total, "segment", p.Segment)
	return nil
}

// meiliSearch queries the configured Meilisearch instance. The bool result
// reports whether the remote engine answered (authoritative, even if empty).
func (s *Server) meiliSearch(ctx context.Context, q string, limit int) ([]store.SearchHit, bool) {
	return s.meiliSearchV13(ctx, q, limit)
}

// aiRelatedContext returns a short list of related published posts for prompt context.
func (s *Server) aiRelatedContext(ctx context.Context, title, content string) string {
	q := strings.TrimSpace(title)
	if q == "" {
		rs := []rune(strings.TrimSpace(content))
		if len(rs) > 20 {
			rs = rs[:20]
		}
		q = string(rs)
	}
	hits, err := s.Store.Search(ctx, q, 3)
	if err != nil || len(hits) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("以下是与当前内容相关的站内文章（仅供保持主题与风格一致，不要照抄原文）：\n")
	for _, h := range hits {
		if strings.TrimSpace(h.Content.Slug) == strings.TrimSpace(title) {
			continue
		}
		ex := textseg.Plain(h.Snippet)
		rs := []rune(ex)
		if len(rs) > 80 {
			rs = rs[:80]
		}
		b.WriteString("- 《" + h.Content.Title + "》：" + string(rs) + "\n")
	}
	if b.Len() < 40 {
		return ""
	}
	return b.String()
}

// copyExportAssets copies embedded theme assets, brand assets and local media
// into a static export directory so exported HTML is self-contained.
func (s *Server) copyExportAssets(exportDir string) (int, error) {
	count := 0
	copyFS := func(fsys fs.FS, prefix, dest string) error {
		if fsys == nil {
			return nil
		}
		return fs.WalkDir(fsys, prefix, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			rel := strings.TrimPrefix(p, prefix)
			rel = strings.TrimPrefix(rel, "/")
			if rel == "" || strings.Contains(rel, "..") {
				return nil
			}
			b, err := fs.ReadFile(fsys, p)
			if err != nil {
				return nil
			}
			target := filepath.Join(exportDir, dest, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil
			}
			if err := os.WriteFile(target, b, 0o644); err == nil {
				count++
			}
			return nil
		})
	}
	_ = copyFS(s.ThemeFS, "themes", "themes")
	_ = copyFS(s.BrandFS, "brand", "assets/brand")
	_ = copyFS(s.BrandFS, ".", "assets/brand")
	// media files
	mediaDir := filepath.Join(s.Cfg.DataDir, "media")
	if st, err := os.Stat(mediaDir); err == nil && st.IsDir() {
		_ = filepath.WalkDir(mediaDir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(mediaDir, p)
			if err != nil {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			target := filepath.Join(exportDir, "media", rel)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil
			}
			if err := os.WriteFile(target, b, 0o644); err == nil {
				count++
			}
			return nil
		})
	}
	return count, nil
}
