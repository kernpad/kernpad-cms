package server

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"kernpad/internal/markdown"
	"kernpad/internal/store"
)

// apiExportWXR exports published posts and pages as WordPress WXR 1.2.
func (s *Server) apiExportWXR(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	posts, _, err := s.Store.ListContent(ctx, store.ContentFilter{Type: "post", Status: "published", Size: 5000})
	if err != nil {
		storeErr(w, err)
		return
	}
	pages, _, err := s.Store.ListContent(ctx, store.ContentFilter{Type: "page", Status: "published", Size: 1000})
	if err != nil {
		storeErr(w, err)
		return
	}
	items := append(posts, pages...)

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">` + "\n")
	b.WriteString("<channel>\n")
	b.WriteString("  <title>" + esc(siteName(ctx, s)) + "</title>\n")
	b.WriteString("  <link>" + esc(s.siteURL(r)) + "</link>\n")
	b.WriteString("  <description>" + esc(s.Store.Settings(ctx)["site.description"]) + "</description>\n")
	b.WriteString("  <language>zh-CN</language>\n")
	b.WriteString("  <wp:wxr_version>1.2</wp:wxr_version>\n")
	b.WriteString("  <generator>Kernpad</generator>\n")
	for _, c := range items {
		var published time.Time
		if c.PublishedAt != nil {
			published = *c.PublishedAt
		}
		if published.IsZero() {
			published = c.UpdatedAt
		}
		if published.IsZero() {
			published = c.CreatedAt
		}
		body := c.ContentHTML
		if strings.TrimSpace(body) == "" {
			body = markdown.Render(c.ContentRaw)
		}
		link := s.siteURL(r) + "/" + c.Slug
		if c.Type == "post" {
			link = s.siteURL(r) + "/posts/" + c.Slug
		}
		b.WriteString("  <item>\n")
		b.WriteString("    <title>" + esc(c.Title) + "</title>\n")
		b.WriteString("    <link>" + esc(link) + "</link>\n")
		b.WriteString("    <pubDate>" + published.Format(time.RFC1123Z) + "</pubDate>\n")
		b.WriteString("    <dc:creator>" + esc(c.AuthorName) + "</dc:creator>\n")
		b.WriteString("    <guid isPermaLink=\"false\">" + esc(c.ID) + "</guid>\n")
		b.WriteString("    <description>" + esc(c.Excerpt) + "</description>\n")
		b.WriteString("    <content:encoded><![CDATA[" + cdata(body) + "]]></content:encoded>\n")
		b.WriteString("    <excerpt:encoded><![CDATA[" + cdata(c.Excerpt) + "]]></excerpt:encoded>\n")
		b.WriteString("    <wp:post_id>" + esc(c.ID) + "</wp:post_id>\n")
		b.WriteString("    <wp:post_date>" + published.Format("2006-01-02 15:04:05") + "</wp:post_date>\n")
		b.WriteString("    <wp:post_name>" + esc(c.Slug) + "</wp:post_name>\n")
		b.WriteString("    <wp:status>publish</wp:status>\n")
		kind := "post"
		if c.Type == "page" {
			kind = "page"
		}
		b.WriteString("    <wp:post_type>" + kind + "</wp:post_type>\n")
		for _, cat := range c.Categories {
			b.WriteString("    <category domain=\"category\" nicename=\"" + esc(cat.Slug) + "\"><![CDATA[" + cdata(cat.Name) + "]]></category>\n")
		}
		for _, tg := range c.Tags {
			b.WriteString("    <category domain=\"post_tag\" nicename=\"" + esc(tg.Slug) + "\"><![CDATA[" + cdata(tg.Name) + "]]></category>\n")
		}
		b.WriteString("  </item>\n")
	}
	b.WriteString("</channel>\n</rss>\n")

	name := fmt.Sprintf("kernpad-wxr-%s.xml", time.Now().Format("20060102-1504"))
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	s.audit(r, "content.export_wxr", "content", "", fmt.Sprintf("导出 %d 条内容", len(items)))
	_, _ = w.Write([]byte(b.String()))
}

func siteName(ctx context.Context, s *Server) string {
	return s.Store.Settings(ctx)["site.title"]
}

func esc(s string) string { return html.EscapeString(s) }

func cdata(s string) string { return strings.ReplaceAll(s, "]]>", "]]]]><![CDATA[>") }
