package server

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/ids"
	"kernpad/internal/model"
	"kernpad/internal/render"
	"kernpad/internal/store"
	"kernpad/internal/textseg"
	"kernpad/internal/widgets"
)

func (s *Server) newFrontPage(ctx context.Context, r *http.Request) *render.Page {
	themeID := ""
	if id := s.themeForRequest(r); id != "" {
		themeID = id
	}
	p := s.Render.NewPage(ctx, themeID)
	s.applyPreviewTheme(r, p)
	if u := userFrom(r); u != nil {
		p.User = u
	}
	if tok, ok := r.Context().Value(csrfCookieCtx).(string); ok && tok != "" {
		p.CSRF = tok
	} else if ck, err := r.Cookie(CSRFCookie); err == nil {
		p.CSRF = ck.Value
	}
	p.BodyClass = "page-" + p.Type
	p.Nonce = nonceFrom(r)
	settings := s.Store.Settings(ctx)
	p.WidgetsFooter = widgets.Render(ctx, s.Store, widgets.Parse(settings["widgets.footer"]))
	p.WidgetsSidebar = widgets.Render(ctx, s.Store, widgets.Parse(settings["widgets.sidebar"]))
	p.CookieConsent = settings["privacy.cookie_consent"] == "1"
	p.CookieText = settings["privacy.cookie_text"]
	p.PrivacyURL = "/privacy"
	return p
}

func (s *Server) siteBase(r *http.Request) string {
	base := strings.TrimRight(s.siteURL(r), "/")
	if base == "" {
		base = "http://" + r.Host
	}
	return base
}

func (s *Server) pagination(r *http.Request, basePath string, page, size, total int) render.Pagination {
	totalPages := (total + size - 1) / size
	if totalPages < 1 {
		totalPages = 1
	}
	p := render.Pagination{Page: page, PageSize: size, Total: total, TotalPages: totalPages, BasePath: basePath}
	if q := r.URL.Query().Get("q"); q != "" {
		p.Query = "q=" + urlQueryEscape(q)
	}
	return p
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (s *Server) renderFront(w http.ResponseWriter, r *http.Request, tpl string, p *render.Page) {
	if err := s.Render.Render(r.Context(), w, tpl, p); err != nil {
		s.Logger.Error("render failed", "template", tpl, "err", err)
	}
}

func (s *Server) frontError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	w.WriteHeader(code)
	_ = s.Render.Render(r.Context(), w, "error.html", s.Render.ErrorPage(r.Context(), code, msg))
}

// handleIndex renders the blog home page.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s.recordPageView(r, "site")
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	const size = 9
	posts, total, err := s.Store.PublishedPosts(ctx, page, size, "")
	if err != nil {
		s.frontError(w, r, http.StatusInternalServerError, "读取文章失败")
		return
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "index"
	p.Title = p.Site.Title
	p.Description = p.Site.Description
	p.Canonical = s.siteBase(r) + "/"
	p.Posts = posts
	featured, _ := s.Store.FeaturedPosts(ctx, 3)
	p.Featured = featured
	p.Pagination = s.pagination(r, "/", page, size, total)
	cats, _ := s.Store.ListTaxonomy(ctx, "category", true)
	p.Categories = cats
	tags, _ := s.Store.ListTaxonomy(ctx, "tag", true)
	p.Tags = tags
	p.Stats = map[string]int{"posts": total}
	s.renderFront(w, r, "index.html", p)
}

// postPath returns the canonical path for a post under the configured
// permalink mode (slug by default, stable ID when seo.permalink_mode=id).
func (s *Server) postPath(ctx context.Context, c *model.Content) string {
	if s.Store.Settings(ctx)["seo.permalink_mode"] == "id" {
		return "/posts/" + c.ID
	}
	return postURL(c.Lang, c.Slug)
}

func (s *Server) handlePost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := chi.URLParam(r, "slug")
	c, err := s.Store.ContentBySlug(ctx, "post", slug)
	if err != nil && len(slug) == 26 {
		c, err = s.Store.ContentByID(ctx, slug)
	}
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	// Permanent link mode: /posts/<id> is canonical, old /posts/<slug> 301s.
	if s.Store.Settings(ctx)["seo.permalink_mode"] == "id" && slug != c.ID {
		target := "/posts/" + c.ID
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	if c.Status != model.ContentPublished && !s.validPreview(r, c.ID) {
		s.handleNotFound(w, r)
		return
	}
	if s.memberGate(w, r, c) {
		return
	}
	if s.validPreview(r, c.ID) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-store")
	}
	s.recordPageView(r, c.ID)
	if c.CoverMediaID != "" {
		c.CoverURL = s.Store.MediaURL(ctx, c.CoverMediaID)
		c.CoverWebP = s.Store.MediaURLFor(ctx, c.CoverMediaID, ".webp")
		c.CoverThumb = s.Store.MediaURLFor(ctx, c.CoverMediaID, ".thumb.jpg")
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "post"
	p.Post = c
	p.Current = c
	p.Title = c.SEOTitle
	if p.Title == "" {
		p.Title = c.Title
	}
	p.Description = c.SEODescription
	if p.Description == "" {
		p.Description = c.Excerpt
	}
	canonical := s.siteBase(r) + s.postPath(ctx, c)
	if c.CanonicalURL != "" {
		canonical = c.CanonicalURL
	}
	p.Canonical = canonical
	p.Lang = normalizeLang(c.Lang)
	if group := pickText(c.GroupID, c.ID); group != "" {
		if siblings, err := s.Store.Translations(ctx, group, c.ID); err == nil {
			selfLangLink := render.LangLink{Label: langLabel(c.Lang), Lang: normalizeLang(c.Lang), URL: s.siteBase(r) + s.postPath(ctx, c)}
			p.LangLinks = append(p.LangLinks, selfLangLink)
			for _, t := range siblings {
				p.LangLinks = append(p.LangLinks, render.LangLink{Label: langLabel(t.Lang), Lang: normalizeLang(t.Lang), URL: s.siteBase(r) + s.postPath(ctx, t)})
			}
		}
	}
	if c.CoverURL != "" {
		p.OGImage = s.siteBase(r) + c.CoverURL
	} else {
		p.OGImage = s.siteBase(r) + "/og/" + c.Slug + ".png"
	}
	p.Prev, p.Next = s.Store.AdjacentPosts(ctx, c)
	if c.CustomType != "" && len(c.CustomFields) > 0 {
		if ct, err := s.Store.ContentTypeBySlug(ctx, c.CustomType); err == nil {
			var defs []model.FieldDef
			_ = json.Unmarshal(ct.Fields, &defs)
			var vals map[string]any
			_ = json.Unmarshal(c.CustomFields, &vals)
			for _, d := range defs {
				v, ok := vals[d.Key]
				if !ok {
					continue
				}
				text := ""
				switch tv := v.(type) {
				case string:
					text = tv
				case bool:
					if tv {
						text = "是"
					} else {
						text = "否"
					}
				case float64:
					text = fmt.Sprintf("%g", tv)
				case []any:
					parts := make([]string, 0, len(tv))
					for _, x := range tv {
						parts = append(parts, fmt.Sprint(x))
					}
					text = strings.Join(parts, "、")
				default:
					text = fmt.Sprint(tv)
				}
				if strings.TrimSpace(text) == "" {
					continue
				}
				p.Fields = append(p.Fields, render.FieldView{Key: d.Key, Label: d.Label, Value: text, Help: d.Help})
			}
		}
	}
	if wm, err := s.Store.ApprovedWebmentionsByContent(ctx, c.ID); err == nil {
		p.Webmentions = wm
	}
	p.Comments, _ = s.Store.ApprovedComments(ctx, c.ID)
	p.CommentCount = len(p.Comments)
	if len(p.Comments) > 0 {
		ids := make([]string, 0, len(p.Comments))
		for _, cm := range p.Comments {
			ids = append(ids, cm.ID)
		}
		if counts, err := s.Store.CommentLikeCounts(ctx, ids); err == nil {
			for i := range p.Comments {
				p.Comments[i].LikeCount = counts[p.Comments[i].ID]
			}
		}
	}
	if pid := strings.TrimSpace(r.URL.Query().Get("reply")); pid != "" {
		for _, cm := range p.Comments {
			if cm.ID == pid {
				p.ReplyTo = cm.ID
				p.ReplyAuthor = cm.Author
				break
			}
		}
	}
	settings := s.Store.Settings(ctx)
	p.CommentOK = settings["comments.enabled"] == "1"
	if p.CommentOK && settings["comments.captcha"] == "on" {
		p.CaptchaID, p.CaptchaQuestion = s.captcha.Issue()
	}
	switch r.URL.Query().Get("comment") {
	case "ok":
		p.Notice = "评论已发布，谢谢。"
	case "pending":
		p.Notice = "评论已提交，审核通过后会展示。"
	case "captcha":
		p.Notice = "验证码不正确，请重新计算后提交。"
	case "slow":
		p.Notice = "提交太频繁了，请稍后再试。"
	case "invalid":
		p.Notice = "请填写昵称、邮箱和 2 字以上的评论。"
	case "fail":
		p.Notice = "提交失败，请稍后重试。"
	}
	s.renderFront(w, r, "post.html", p)
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := strings.Trim(chi.URLParam(r, "slug"), "/")
	c, err := s.Store.ContentBySlug(ctx, "page", slug)
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	if c.Status != model.ContentPublished && !s.validPreview(r, c.ID) {
		s.handleNotFound(w, r)
		return
	}
	if s.memberGate(w, r, c) {
		return
	}
	if s.validPreview(r, c.ID) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-store")
	}
	if c.CoverMediaID != "" {
		c.CoverURL = s.Store.MediaURL(ctx, c.CoverMediaID)
		c.CoverWebP = s.Store.MediaURLFor(ctx, c.CoverMediaID, ".webp")
		c.CoverThumb = s.Store.MediaURLFor(ctx, c.CoverMediaID, ".thumb.jpg")
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "page"
	p.Post = c
	p.Current = c
	p.Title = c.SEOTitle
	if p.Title == "" {
		p.Title = c.Title
	}
	p.Description = c.SEODescription
	if p.Description == "" {
		p.Description = c.Excerpt
	}
	p.Canonical = s.siteBase(r) + "/" + c.Slug
	p.Children = c.Children
	if c.Template != "" && c.Template != "default" && c.Template != "page.html" &&
		s.Landing != nil && s.Landing.Has(c.Template) {
		lp := &render.LandingPage{
			ID:          c.Template,
			Site:        p.Site,
			Content:     c,
			Body:        template.HTML(c.ContentHTML),
			Title:       p.Title,
			Description: firstLandingDescription(c, p),
			Canonical:   p.Canonical,
			OGImage:     p.OGImage,
			Year:        p.Site.Year,
		}
		var buf bytes.Buffer
		if err := s.Landing.Render(&buf, c.Template, lp); err == nil {
			out := buf.Bytes()
			if nonce := nonceFrom(r); nonce != "" {
				out = bytes.Replace(out, []byte("<script>"), []byte(`<script nonce="`+nonce+`">`), 1)
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(out)
			return
		}
	}
	s.renderFront(w, r, "page.html", p)
}

func (s *Server) handleArchives(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	posts, err := s.Store.PublishedPostsAll(ctx, 500)
	if err != nil {
		s.frontError(w, r, http.StatusInternalServerError, "读取归档失败")
		return
	}
	groups := make([]render.ArchiveGroup, 0, 8)
	var cur *render.ArchiveGroup
	for _, p := range posts {
		if p.PublishedAt == nil {
			continue
		}
		y := p.PublishedAt.Year()
		if cur == nil || cur.Year != y {
			groups = append(groups, render.ArchiveGroup{Year: y, Label: strconv.Itoa(y) + " 年"})
			cur = &groups[len(groups)-1]
		}
		cur.Posts = append(cur.Posts, p)
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "archives"
	p.Title = "归档"
	p.Description = "按时间浏览全部文章"
	p.Canonical = s.siteBase(r) + "/archives"
	p.ArchiveGroups = groups
	p.Stats = map[string]int{"posts": len(posts)}
	s.renderFront(w, r, "archives.html", p)
}

func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cats, err := s.Store.ListTaxonomy(ctx, "category", true)
	if err != nil {
		s.frontError(w, r, http.StatusInternalServerError, "读取分类失败")
		return
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "categories"
	p.Title = "分类"
	p.Description = "按分类浏览文章"
	p.Canonical = s.siteBase(r) + "/categories"
	p.Taxonomies = cats
	s.renderFront(w, r, "categories.html", p)
}

func (s *Server) handleCategory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := chi.URLParam(r, "slug")
	t, err := s.Store.TaxonomyBySlug(ctx, "category", slug)
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const size = 10
	posts, total, err := s.Store.PublishedPosts(ctx, page, size, t.ID)
	if err != nil {
		s.frontError(w, r, http.StatusInternalServerError, "读取分类文章失败")
		return
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "category"
	p.Taxonomy = t
	p.Title = t.Name
	p.Description = t.Description
	p.Canonical = s.siteBase(r) + "/categories/" + t.Slug
	p.Posts = posts
	p.Pagination = s.pagination(r, "/categories/"+t.Slug, page, size, total)
	s.renderFront(w, r, "category.html", p)
}

func (s *Server) handleTags(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tags, err := s.Store.ListTaxonomy(ctx, "tag", true)
	if err != nil {
		s.frontError(w, r, http.StatusInternalServerError, "读取标签失败")
		return
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "tags"
	p.Title = "标签"
	p.Description = "按标签浏览文章"
	p.Canonical = s.siteBase(r) + "/tags"
	p.Taxonomies = tags
	s.renderFront(w, r, "tags.html", p)
}

func (s *Server) handleTag(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.Store.TaxonomyBySlug(ctx, "tag", chi.URLParam(r, "slug"))
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const size = 10
	posts, total, err := s.Store.PublishedPosts(ctx, page, size, t.ID)
	if err != nil {
		s.frontError(w, r, http.StatusInternalServerError, "读取标签文章失败")
		return
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "tag"
	p.Taxonomy = t
	p.Title = "标签：" + t.Name
	p.Canonical = s.siteBase(r) + "/tags/" + t.Slug
	p.Posts = posts
	p.Pagination = s.pagination(r, "/tags/"+t.Slug, page, size, total)
	s.renderFront(w, r, "tag.html", p)
}

func (s *Server) handleAuthor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := s.Store.UserByID(ctx, chi.URLParam(r, "id"))
	if err != nil {
		s.handleNotFound(w, r)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const size = 10
	posts, total, _ := s.Store.PostsByAuthor(ctx, u.ID, page, size)
	p := s.newFrontPage(ctx, r)
	p.Type = "author"
	p.Author = &render.Author{ID: u.ID, Name: u.DisplayName, Bio: u.Bio, PostCount: total}
	if u.AvatarID != "" {
		p.Author.AvatarURL = s.Store.MediaURL(ctx, u.AvatarID)
	}
	p.Title = u.DisplayName + " 的文章"
	p.Canonical = s.siteBase(r) + "/authors/" + u.ID
	p.Posts = posts
	p.Pagination = s.pagination(r, "/authors/"+u.ID, page, size, total)
	s.renderFront(w, r, "author.html", p)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 100 {
		q = string([]rune(q)[:100])
	}
	p := s.newFrontPage(ctx, r)
	p.Type = "search"
	p.Query = q
	p.Robots = "noindex,follow"
	p.Title = "搜索"
	if q != "" {
		p.Title = "搜索：" + q
		var hits []store.SearchHit
		var err error
		if mh, ok := s.meiliSearch(ctx, q, 50); ok {
			hits = mh
		} else {
			hits, err = s.Store.Search(ctx, q, 50)
		}
		_ = s.Store.RecordSearch(ctx, q, len(hits))
		if err != nil {
			s.frontError(w, r, http.StatusInternalServerError, "搜索失败")
			return
		}
		for _, h := range hits {
			if h.Content.CoverMediaID != "" {
				h.Content.CoverURL = s.Store.MediaURL(ctx, h.Content.CoverMediaID)
				h.Content.CoverWebP = s.Store.MediaURLFor(ctx, h.Content.CoverMediaID, ".webp")
				h.Content.CoverThumb = s.Store.MediaURLFor(ctx, h.Content.CoverMediaID, ".thumb.jpg")
			}
			snippet := textseg.Plain(h.Snippet)
			if rs := []rune(snippet); len(rs) > 140 {
				snippet = string(rs[:140]) + "…"
			}
			p.Results = append(p.Results, render.SearchResult{Post: h.Content, Snippet: snippet})
		}
	}
	p.Canonical = s.siteBase(r) + "/search"
	s.renderFront(w, r, "search.html", p)
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	_ = s.Render.Render(r.Context(), w, "error.html", s.Render.ErrorPage(r.Context(), http.StatusNotFound, ""))
}

// --- comments ---

func (s *Server) handleCommentPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings := s.Store.Settings(ctx)
	if settings["comments.enabled"] != "1" {
		http.Error(w, "评论功能已关闭", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		_ = r.ParseMultipartForm(8 << 20)
	} else if err := r.ParseForm(); err != nil {
		http.Error(w, "表单格式不正确", http.StatusBadRequest)
		return
	}
	// honeypot field: real users never fill this hidden input
	if strings.TrimSpace(r.FormValue("website")) != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	contentID := strings.TrimSpace(r.FormValue("content_id"))
	c, err := s.Store.ContentByID(ctx, contentID)
	if err != nil || c.Status != model.ContentPublished {
		http.Error(w, "文章不存在", http.StatusNotFound)
		return
	}
	if settings["comments.captcha"] == "on" {
		if !s.captcha.Verify(r.FormValue("captcha_id"), r.FormValue("captcha")) {
			http.Redirect(w, r, "/posts/"+c.Slug+"?comment=captcha#comments", http.StatusSeeOther)
			return
		}
	}
	author := strings.TrimSpace(r.FormValue("author"))
	email := strings.TrimSpace(r.FormValue("email"))
	body := strings.TrimSpace(r.FormValue("body"))
	imgURL := ""
	if f, fh, err := r.FormFile("image"); err == nil {
		defer f.Close()
		if fh.Size > 2<<20 {
			http.Redirect(w, r, "/posts/"+c.Slug+"?comment=image_big#comments", http.StatusSeeOther)
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, 2<<20+1))
		if err == nil {
			if u, err := s.saveCommentImage(data); err == nil {
				imgURL = u
			}
		}
	}
	ip := clientIP(r)
	if !s.limiter.Allow("comment:"+ip, 0.1, 5) {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=slow#comments", http.StatusSeeOther)
		return
	}
	if author == "" || len([]rune(author)) > 40 {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=invalid#comments", http.StatusSeeOther)
		return
	}
	if !strings.Contains(email, "@") || len(email) > 120 {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=invalid#comments", http.StatusSeeOther)
		return
	}
	if (len([]rune(body)) < 2 && imgURL == "") || len([]rune(body)) > 5000 {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=invalid#comments", http.StatusSeeOther)
		return
	}
	status := "approved"
	if settings["comments.require_approval"] == "1" {
		status = "pending"
	}
	parentID := strings.TrimSpace(r.FormValue("parent_id"))
	if parentID != "" {
		parent, err := s.Store.CommentByID(ctx, parentID)
		if err != nil || parent.ContentID != c.ID || parent.Status != "approved" {
			parentID = ""
		}
	}
	if key := strings.TrimSpace(settings["comments.akismet_key"]); key != "" {
		site := settings["site.url"]
		if site == "" {
			site = "https://" + r.Host
		}
		perm := "https://" + r.Host + "/posts/" + c.Slug
		if spam, err := akismetCheck(ctx, key, site, ip, author, email, body, perm, r.UserAgent()); err == nil && spam {
			status = "spam"
		}
	}
	cm := &model.Comment{ContentID: c.ID, ParentID: parentID, Author: author, Email: email,
		Body: markdownSanitize(markdownRender(body)), ImageURL: imgURL, Status: status, IP: ip, UA: r.UserAgent()}
	if err := s.Store.CreateComment(ctx, cm); err != nil {
		http.Redirect(w, r, "/posts/"+c.Slug+"?comment=fail#comments", http.StatusSeeOther)
		return
	}
	s.audit(r, "comment.create", "comment", cm.ID, "新评论 by "+author)
	if status == "pending" {
		s.notifyIMEvent(r.Context(), "comment", cm.Author+" · "+c.Title)
		s.pushToAdmins("新评论待审核", cm.Author+" · "+c.Title, "/admin/comments")
	}
	if settings["comments.notify_email"] == "on" {
		go s.notifyCommentEmail(c, cm)
	}
	s.emit("comment.created", map[string]any{
		"id": cm.ID, "content_id": c.ID, "content_title": c.Title, "author": author, "status": status,
	})
	title := "新评论"
	if status == "pending" {
		title = "新评论待审核"
	}
	s.Store.NotifyRoles(ctx, []string{"owner", "admin", "editor"}, "comment", title,
		author+" 评论了《"+c.Title+"》", "/admin/comments")
	if strings.TrimSpace(r.FormValue("subscribe")) != "" {
		_, _ = s.Store.SubscribeComment(ctx, c.ID, email)
	}
	go s.afterCommentCreated(context.Background(), c, cm)
	target := "/posts/" + c.Slug + "?comment=ok#comments"
	if status == "pending" {
		target = "/posts/" + c.Slug + "?comment=pending#comments"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// --- feeds, sitemap, robots, favicon ---

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	base := s.siteBase(r)
	fmt.Fprintf(w, "User-agent: *\nDisallow: /admin\nDisallow: /api/\nAllow: /\n\nSitemap: %s/sitemap.xml\n", base)
}

func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	posts, err := s.Store.PublishedPostsAll(ctx, 30)
	if err != nil {
		http.Error(w, "feed unavailable", http.StatusInternalServerError)
		return
	}
	base := s.siteBase(r)
	st := s.Store.Settings(ctx)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">` + "\n<channel>\n")
	writeXMLText(&b, "title", st["site.title"])
	writeXMLText(&b, "link", base+"/")
	writeXMLText(&b, "description", st["site.description"])
	writeXMLText(&b, "language", "zh-CN")
	b.WriteString(`<atom:link href="` + xmlEscape(base+"/feed.xml") + `" rel="self" type="application/rss+xml"/>` + "\n")
	for _, p := range posts {
		b.WriteString("<item>\n")
		writeXMLText(&b, "title", p.Title)
		writeXMLText(&b, "link", base+"/posts/"+p.Slug)
		writeXMLText(&b, "guid", base+"/posts/"+p.Slug)
		if p.PublishedAt != nil {
			writeXMLText(&b, "pubDate", p.PublishedAt.Format(time.RFC1123Z))
		}
		writeXMLText(&b, "description", p.Excerpt)
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel>\n</rss>\n")
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func writeXMLText(b *strings.Builder, tag, val string) {
	b.WriteString("<" + tag + ">" + xmlEscape(val) + "</" + tag + ">\n")
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	base := s.siteBase(r)
	posts, pages, taxonomy := s.sitemapSections(ctx, base)
	// Large sites get a sitemap index; small sites keep a single urlset.
	if len(posts) > 500 {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
		b.WriteString(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		for _, name := range []string{"posts", "pages", "taxonomy"} {
			b.WriteString("<sitemap><loc>" + xmlEscape(base+"/sitemap-"+name+".xml") + "</loc><lastmod>" + time.Now().Format("2006-01-02") + "</lastmod></sitemap>\n")
		}
		b.WriteString("</sitemapindex>\n")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write([]byte(b.String()))
		return
	}
	var urls []sitemapURL
	urls = append(urls, sitemapURL{Loc: base + "/", LastMod: time.Now().Format("2006-01-02")})
	urls = append(urls, sitemapURL{Loc: base + "/archives"})
	urls = append(urls, sitemapURL{Loc: base + "/categories"})
	urls = append(urls, posts...)
	urls = append(urls, pages...)
	urls = append(urls, taxonomy...)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	writeSitemapURLs(&b, urls)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

type sitemapURL struct {
	Loc     string
	LastMod string
	Images  []string
}

func (s *Server) sitemapSections(ctx context.Context, base string) (posts, pages, taxonomy []sitemapURL) {
	mode := s.Store.Settings(ctx)["seo.permalink_mode"]
	list, _ := s.Store.PublishedPostsAll(ctx, 5000)
	for _, p := range list {
		lm := time.Now().Format("2006-01-02")
		if p.PublishedAt != nil {
			lm = p.PublishedAt.Format("2006-01-02")
		}
		ref := p.Slug
		if mode == "id" {
			ref = p.ID
		}
		u := sitemapURL{Loc: base + "/posts/" + ref, LastMod: lm}
		if p.CoverMediaID != "" {
			if img := s.Store.MediaURL(ctx, p.CoverMediaID); img != "" {
				if strings.HasPrefix(img, "/") {
					img = base + img
				}
				u.Images = append(u.Images, img)
			}
		}
		for _, img := range contentImageURLs(p.ContentRaw, base) {
			if !containsString(u.Images, img) {
				u.Images = append(u.Images, img)
			}
		}
		posts = append(posts, u)
	}
	plist, _ := s.Store.PublishedPagesAll(ctx)
	for _, p := range plist {
		pages = append(pages, sitemapURL{Loc: base + "/" + p.Slug, LastMod: p.UpdatedAt.Format("2006-01-02")})
	}
	for _, kind := range []string{"category", "tag"} {
		items, _ := s.Store.ListTaxonomy(ctx, kind, false)
		prefix := "/categories/"
		if kind == "tag" {
			prefix = "/tags/"
		}
		for _, t := range items {
			taxonomy = append(taxonomy, sitemapURL{Loc: base + prefix + t.Slug, LastMod: time.Now().Format("2006-01-02")})
		}
	}
	return posts, pages, taxonomy
}

// handleSitemapSegment serves one section of the segmented sitemap.
func (s *Server) handleSitemapSegment(section string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		posts, pages, taxonomy := s.sitemapSections(r.Context(), s.siteBase(r))
		var urls []sitemapURL
		switch section {
		case "posts":
			urls = posts
		case "pages":
			urls = pages
		case "taxonomy":
			urls = taxonomy
		}
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
		writeSitemapURLs(&b, urls)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write([]byte(b.String()))
	}
}

func writeSitemapURLs(b *strings.Builder, urls []sitemapURL) {
	hasImages := false
	for _, u := range urls {
		if len(u.Images) > 0 {
			hasImages = true
			break
		}
	}
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"`)
	if hasImages {
		b.WriteString(` xmlns:image="http://www.google.com/schemas/sitemap-image/1.1"`)
	}
	b.WriteString(">\n")
	for _, u := range urls {
		b.WriteString("<url><loc>" + xmlEscape(u.Loc) + "</loc><lastmod>" + u.LastMod + "</lastmod>")
		for _, img := range u.Images {
			b.WriteString("<image:image><image:loc>" + xmlEscape(img) + "</image:loc></image:image>")
		}
		b.WriteString("</url>\n")
	}
	b.WriteString("</urlset>\n")
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	if s.BrandFS != nil {
		if data, err := fs.ReadFile(s.BrandFS, "brand/favicon.ico"); err == nil {
			w.Header().Set("Content-Type", "image/x-icon")
			w.Header().Set("Cache-Control", "public, max-age=604800")
			_, _ = w.Write(data)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveCommentImage stores a comment attachment. Only raster images are
// accepted; the file is re-encoded to strip metadata and kept out of the
// public media library on purpose.
func (s *Server) saveCommentImage(data []byte) (string, error) {
	ct := http.DetectContentType(data)
	var ext string
	switch ct {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	default:
		return "", fmt.Errorf("unsupported image type %s", ct)
	}
	dir := filepath.Join(s.Cfg.DataDir, "uploads", "comments")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := ids.New() + ext
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", err
	}
	return "/uploads/comments/" + name, nil
}

var (
	mdImageRe = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)`)
	htmlImgRe = regexp.MustCompile(`<img[^>]+src="([^"]+)"`)
)

// contentImageURLs extracts absolute image URLs from Markdown/HTML bodies for
// the image sitemap. Relative /media paths are joined with the site base.
func contentImageURLs(raw, base string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	for _, re := range []*regexp.Regexp{mdImageRe, htmlImgRe} {
		for _, m := range re.FindAllStringSubmatch(raw, -1) {
			if len(m) < 2 {
				continue
			}
			u := strings.TrimSpace(m[1])
			if u == "" || strings.HasPrefix(u, "data:") {
				continue
			}
			if strings.HasPrefix(u, "/") {
				u = base + u
			}
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				out = append(out, u)
			}
		}
	}
	return out
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
