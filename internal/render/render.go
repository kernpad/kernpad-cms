// Package render turns page data into HTML using the active theme. It is the
// fourth layer of the template system: themes supply markup, the renderer owns
// the pipeline (fallbacks, slots, cache headers, error pages).
package render

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/model"
	"kernpad/internal/store"
	"kernpad/internal/theme"
)

type Link struct {
	Label  string `json:"label"`
	URL    string `json:"url"`
	Key    string `json:"key,omitempty"`
	Active bool   `json:"active"`
	Icon   string `json:"icon,omitempty"`
}

type Site struct {
	Title       string
	Tagline     string
	Description string
	URL         string
	Language    string
	LogoURL     string
	FaviconURL  string
	Nav         []Link
	FooterLinks []Link
	Social      []Link
	ICP         string
	ICPLink     string
	ICPIcon     string
	Police      string
	PoliceLink  string
	PoliceIcon  string
	Copyright   string
	ShowICP     bool
	ShowPolice  bool
	ShowCopy    bool
	ShowSocial  bool
	ShowAdmin   bool
	ThemeColor  string
	Version     string
	Year        int

	// Editorial chrome (v1.5): announcement bar, 404 copy and search hints.
	AnnouncementEnabled bool
	Announcement        string
	AnnouncementLink    string
	NotFoundText        string
	HotWords            []string
}

// ThemeView exposes theme metadata and custom settings to templates.
type ThemeView struct {
	ID           string
	Name         string
	Version      string
	AssetDir     string
	AssetVersion string
	Settings     map[string]string
}

func (t ThemeView) Asset(p string) string {
	u := t.AssetDir + "/" + strings.TrimPrefix(p, "/")
	if t.AssetVersion != "" {
		u += "?v=" + t.AssetVersion
	}
	return u
}

type Pagination struct {
	Page       int
	PageSize   int
	Total      int
	TotalPages int
	BasePath   string
	Query      string
	Pages      []PageLink
}

type PageLink struct {
	Number  int
	URL     string
	Current bool
}

func (p Pagination) HasPrev() bool   { return p.Page > 1 }
func (p Pagination) HasNext() bool   { return p.Page < p.TotalPages }
func (p Pagination) PrevURL() string { return p.link(p.Page - 1) }
func (p Pagination) NextURL() string { return p.link(p.Page + 1) }
func (p Pagination) link(n int) string {
	if n < 1 {
		n = 1
	}
	if n > p.TotalPages {
		n = p.TotalPages
	}
	if n <= 1 {
		if p.Query != "" {
			return p.BasePath + "?" + p.Query
		}
		return p.BasePath
	}
	q := p.Query
	if q != "" {
		q += "&"
	}
	return fmt.Sprintf("%s?%spage=%d", p.BasePath, q, n)
}

type SearchResult struct {
	Post    *model.Content
	Snippet string
}

// ArchiveGroup groups published posts by year for the archives page.
type ArchiveGroup struct {
	Year  int
	Label string
	Posts []*model.Content
}

type Author struct {
	ID        string
	Name      string
	Bio       string
	AvatarURL string
	PostCount int
}

// Page is the single data structure handed to every theme template.
type LangLink struct {
	Label string
	Lang  string
	URL   string
}

type Page struct {
	Type         string
	Lang         string
	T            map[string]string
	Site         Site
	Theme        ThemeView
	Title        string
	Description  string
	Canonical    string
	OGImage      string
	LangLinks    []LangLink
	Robots       string
	BodyClass    string
	PreviewTheme string

	Post       *model.Content
	Posts      []*model.Content
	Current    *model.Content
	Taxonomy   *model.Taxonomy
	Taxonomies []model.Taxonomy
	Tags       []model.Taxonomy
	Categories []model.Taxonomy
	Author     *Author

	Comments        []model.Comment
	CommentCount    int
	Fields          []FieldView
	Webmentions     []*model.Webmention
	CommentOK       bool
	CaptchaID       string
	CaptchaQuestion string
	ReplyTo         string
	ReplyAuthor     string

	Query   string
	Results []SearchResult

	Pagination Pagination

	Prev *model.Content
	Next *model.Content

	Featured []*model.Content

	Nonce     string
	CustomCSS template.CSS
	CustomJS  template.JS

	ArchiveGroups []ArchiveGroup
	Children      []*model.Content

	User  *model.User
	CSRF  string
	Slots map[string]template.HTML

	WidgetsFooter  template.HTML
	WidgetsSidebar template.HTML

	ErrorCode    int
	ErrorMessage string
	Notice       string

	// Privacy chrome: cookie consent banner and policy link.
	CookieConsent bool
	CookieText    string
	PrivacyURL    string

	Now   time.Time
	Stats map[string]int
}

// Renderer renders pages for one Kernpad installation.
type Renderer struct {
	Themes      *theme.Set
	Settings    func(context.Context) map[string]string
	MediaURL    func(context.Context, string) string
	Version     string
	Slots       func(ctx context.Context, slot string, page map[string]any) template.HTML
	SiteBaseURL string
}

// BuildSite assembles the global site chrome for the given settings.
func (r *Renderer) BuildSite(ctx context.Context) Site {
	st := r.Settings(ctx)
	site := Site{
		Title:       st["site.title"],
		Tagline:     st["site.tagline"],
		Description: st["site.description"],
		URL:         firstNonEmpty(st["site.url"], r.SiteBaseURL),
		Language:    firstNonEmpty(st["site.language"], "zh-CN"),
		LogoURL:     "/assets/brand/mark.svg",
		FaviconURL:  "/favicon.ico",
		ICP:         st["beian.icp"],
		ICPLink:     beianICPLink(st["beian.icp"]),
		ICPIcon:     beianIconOrDefault(st["beian.icp_icon"], beianDefaultICPIcon),
		Police:      st["beian.police"],
		PoliceLink:  beianPoliceLink(st["beian.police"]),
		PoliceIcon:  beianIconOrDefault(st["beian.police_icon"], beianDefaultPoliceIcon),
		Copyright:   st["beian.copyright"],
		ShowICP:     st["footer.show_icp"] == "1",
		ShowPolice:  st["footer.show_police"] == "1",
		ShowCopy:    st["footer.show_copy"] == "1",
		ShowSocial:  st["footer.show_social"] == "1",
		ShowAdmin:   st["appearance.admin_link"] == "1",
		ThemeColor:  st["appearance.primary"],
		Version:     r.Version,
		Year:        time.Now().Year(),

		AnnouncementEnabled: st["appearance.announcement_enabled"] == "1",
		Announcement:        st["appearance.announcement_text"],
		AnnouncementLink:    st["appearance.announcement_link"],
		NotFoundText:        st["site.not_found_text"],
	}
	for _, w := range strings.FieldsFunc(st["seo.hot_words"], func(r rune) bool { return r == ',' || r == '，' || r == ';' || r == '；' }) {
		if w = strings.TrimSpace(w); w != "" {
			site.HotWords = append(site.HotWords, w)
		}
	}
	if st["site.logo_media_id"] != "" && r.MediaURL != nil {
		if u := r.MediaURL(ctx, st["site.logo_media_id"]); u != "" {
			site.LogoURL = u
		}
	}
	if st["site.favicon_media_id"] != "" && r.MediaURL != nil {
		if u := r.MediaURL(ctx, st["site.favicon_media_id"]); u != "" {
			site.FaviconURL = u
		}
	}
	site.Nav = decodeLinks(st["menu.primary"])
	site.FooterLinks = decodeLinks(st["menu.footer"])
	site.Social = decodeLinks(st["footer.social_links"])
	return site
}

func decodeLinks(raw string) []Link {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []Link
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	for i := range out {
		if out[i].Key == "" {
			out[i].Key = out[i].URL
		}
	}
	return out
}

// NewPage returns a Page pre-filled with site chrome, theme settings and user.
func (r *Renderer) NewPage(ctx context.Context, themeID string) *Page {
	st := r.Settings(ctx)
	if themeID == "" {
		themeID = st["appearance.theme"]
	}
	t := r.Themes.Get(themeID)
	if t == nil {
		return &Page{Site: r.BuildSite(ctx), Now: time.Now(), Slots: map[string]template.HTML{}, Lang: Lang(st["site.language"]), T: Dict(st["site.language"])}
	}
	var stored map[string]string
	if raw := st["theme."+t.ID+".settings"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &stored)
	}
	view := ThemeView{
		ID:           t.ID,
		Name:         t.Name,
		Version:      t.Version,
		AssetDir:     "/themes/" + t.ID + "/assets",
		AssetVersion: r.Version,
		Settings:     t.DefaultSettings(stored),
	}
	return &Page{
		Site:      r.BuildSite(ctx),
		Theme:     view,
		Lang:      Lang(st["site.language"]),
		T:         Dict(st["site.language"]),
		Now:       time.Now(),
		Slots:     map[string]template.HTML{},
		CustomCSS: template.CSS(st["theme.custom_css"]),
		CustomJS:  template.JS(st["theme.custom_js"]),
	}
}

// SiteAttr returns a slot's HTML or empty.
func (r *Renderer) slotHTML(ctx context.Context, name string, p *Page) template.HTML {
	if r.Slots == nil {
		return ""
	}
	return r.Slots(ctx, name, slotPageData(p))
}

// slotPageData exposes the page facts plugins usually need (URL, title,
// description, type, publish time) without letting them mutate Site.
func slotPageData(p *Page) map[string]any {
	if p == nil {
		return nil
	}
	data := map[string]any{
		"title":       p.Title,
		"url":         p.Canonical,
		"description": p.Description,
		"type":        p.Type,
		"site":        p.Site.Title,
	}
	var author, published string
	if p.Post != nil {
		author = p.Post.AuthorName
		if p.Post.PublishedAt != nil && !p.Post.PublishedAt.IsZero() && p.Post.PublishedAt.Year() > 1970 {
			published = p.Post.PublishedAt.Format(time.RFC3339)
		}
	}
	data["author"] = author
	data["published"] = published
	return data
}

// Render executes tplName on the active theme and writes the response. Missing
// templates fall back to the built-in theme and finally to a plain error page,
// so a broken theme never yields a blank screen.
func (r *Renderer) Render(ctx context.Context, w http.ResponseWriter, tplName string, p *Page) error {
	st := r.Settings(ctx)
	t := r.Themes.Get(firstNonEmpty(p.Theme.ID, st["appearance.theme"]))
	fallback := r.Themes.Get("nova")
	if p.Slots == nil {
		p.Slots = map[string]template.HTML{}
	}
	for _, slot := range []string{"head", "header", "content_start", "content_end", "footer", "scripts"} {
		if _, ok := p.Slots[slot]; !ok {
			p.Slots[slot] = r.slotHTML(ctx, slot, p)
		}
	}
	var buf bytes.Buffer
	var err error
	// Page templates are content blocks consumed by layout.html, so the
	// layout is always the entry point; executing the block file directly
	// would only emit its surrounding whitespace.
	execName := tplName
	if execName != "layout.html" && t != nil && t.Has("layout.html") {
		execName = "layout.html"
	}
	if t != nil && t.Has(execName) {
		err = t.Render(&buf, execName, p)
		if err != nil {
			buf.Reset()
			err = fmt.Errorf("theme %s render %s: %w", t.ID, execName, err)
		}
	}
	if buf.Len() == 0 && fallback != nil && fallback.Has("layout.html") {
		err = fallback.Render(&buf, "layout.html", p)
	}
	if buf.Len() == 0 {
		renderInternalError(&buf, p, err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, werr := w.Write(buf.Bytes())
	if err != nil {
		return err
	}
	return werr
}

func renderInternalError(buf *bytes.Buffer, p *Page, cause error) {
	title := "页面暂时无法显示"
	if p != nil && p.ErrorCode == 404 {
		title = "页面走丢了"
	}
	buf.WriteString("<!doctype html><html lang=\"zh-CN\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	buf.WriteString("<title>" + title + "</title>")
	buf.WriteString(`<body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#F9FAFE;color:#1E1B4B;font-family:system-ui,-apple-system,'PingFang SC','Microsoft YaHei',sans-serif">`)
	buf.WriteString(`<div style="text-align:center;padding:48px 24px"><div style="font-size:64px;font-weight:800;background:linear-gradient(135deg,#4F46E5,#A855F7);-webkit-background-clip:text;background-clip:text;color:transparent">K</div><h1 style="font-size:22px;margin:16px 0 8px">` + title + `</h1><p style="color:#6B7280;margin:0 0 24px">请稍后刷新重试，或返回首页。</p><a href="/" style="display:inline-block;padding:12px 24px;border-radius:999px;background:#4F46E5;color:#fff;text-decoration:none">回到首页</a></div></body></html>`)
	if cause != nil {
		buf.WriteString("<!-- " + template.HTMLEscapeString(cause.Error()) + " -->")
	}
}

// ErrorPage builds a page for 404/500 responses.
func (r *Renderer) ErrorPage(ctx context.Context, code int, msg string) *Page {
	p := r.NewPage(ctx, "")
	p.Type = "error"
	p.ErrorCode = code
	p.ErrorMessage = msg
	p.Title = strconv.Itoa(code)
	if code == 404 {
		p.Title = "页面走丢了"
		p.Description = "你访问的页面不存在，或者已经被移动。"
	} else {
		p.Title = "出了点小问题"
		p.Description = msg
	}
	return p
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

var _ = store.SearchHit{}
