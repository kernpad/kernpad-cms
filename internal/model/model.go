// Package model holds the core domain types shared by the store, services and
// HTTP layers.
package model

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"
)

// permalinkIDMode is set per request by the server from seo.permalink_mode.
// Kernpad is single-tenant, so a process-wide flag is enough and keeps
// Content.URL() usable from every theme template without extra plumbing.
var permalinkIDMode atomic.Bool

// SetPermalinkIDMode switches generated post URLs between slug and stable ID.
func SetPermalinkIDMode(v bool) { permalinkIDMode.Store(v) }

const (
	RoleSuperAdmin = "super_admin"
	RoleAdmin      = "admin"
	RoleEditor     = "editor"
	RoleAuthor     = "author"
	RoleContrib    = "contributor"
	RoleSubscriber = "subscriber"
)

const (
	ContentDraft     = "draft"
	ContentScheduled = "scheduled"
	ContentPublished = "published"
	ContentArchived  = "archived"
	ContentTrash     = "trash"
)

type User struct {
	ID           string     `json:"id"`
	Username     string     `json:"username"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"`
	DisplayName  string     `json:"display_name"`
	Role         string     `json:"role"`
	Status       string     `json:"status"`
	AvatarID     string     `json:"avatar_media_id,omitempty"`
	AvatarURL    string     `json:"avatar_url,omitempty"`
	Bio          string     `json:"bio"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
}

func (u *User) Name() string {
	if u == nil {
		return ""
	}
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

type Content struct {
	ID             string          `json:"id"`
	Type           string          `json:"type"`
	Slug           string          `json:"slug"`
	Title          string          `json:"title"`
	Excerpt        string          `json:"excerpt"`
	ContentRaw     string          `json:"content_raw"`
	ContentHTML    string          `json:"content_html"`
	Status         string          `json:"status"`
	Version        int             `json:"version"`
	AuthorID       string          `json:"author_id"`
	AuthorName     string          `json:"author_name,omitempty"`
	AuthorAvatarID string          `json:"author_avatar_id,omitempty"`
	ParentID       string          `json:"parent_id,omitempty"`
	SortOrder      int             `json:"sort_order"`
	Template       string          `json:"template"`
	Lang           string          `json:"lang"`
	GroupID        string          `json:"group_id"`
	Access         string          `json:"access,omitempty"`
	CustomType     string          `json:"custom_type,omitempty"`
	CustomFields   json.RawMessage `json:"custom_fields,omitempty"`
	Pinned         bool            `json:"pinned"`
	Featured       bool            `json:"featured"`
	CoverMediaID   string          `json:"cover_media_id,omitempty"`
	CoverURL       string          `json:"cover_url,omitempty"`
	CoverWebP      string          `json:"cover_webp,omitempty"`
	CoverThumb     string          `json:"cover_thumb,omitempty"`
	SEOTitle       string          `json:"seo_title"`
	SEODescription string          `json:"seo_description"`
	CanonicalURL   string          `json:"canonical_url"`
	ReviewState    string          `json:"review_state,omitempty"`
	ScheduledAt    *time.Time      `json:"scheduled_at,omitempty"`
	PublishedAt    *time.Time      `json:"published_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
	DeletedAt      *time.Time      `json:"deleted_at,omitempty"`
	TrashExpiresAt *time.Time      `json:"trash_expires_at,omitempty"`

	Categories []Taxonomy `json:"categories,omitempty"`
	Tags       []Taxonomy `json:"tags,omitempty"`
	Children   []*Content `json:"children,omitempty"`
}

func (c *Content) IsPublished() bool { return c.Status == ContentPublished }

// URL returns the public path of the content item.
func (c *Content) URL() string {
	if c == nil {
		return "/"
	}
	if c.Type == "page" {
		return "/" + strings.TrimPrefix(c.Slug, "/")
	}
	if permalinkIDMode.Load() && c.ID != "" {
		return "/posts/" + c.ID
	}
	return "/posts/" + c.Slug
}

// Initials returns up to two characters for an avatar placeholder.
func (c *Content) Initials() string {
	return initials(c.AuthorName)
}

func initials(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) == 0 {
		return "K"
	}
	if len(r) >= 2 {
		return string(r[:2])
	}
	return string(r)
}

type Revision struct {
	ID            string    `json:"id"`
	ContentID     string    `json:"content_id"`
	Version       int       `json:"version"`
	Title         string    `json:"title"`
	ContentRaw    string    `json:"content_raw"`
	ContentHTML   string    `json:"content_html"`
	AuthorID      string    `json:"author_id"`
	AuthorName    string    `json:"author_name,omitempty"`
	ChangeSummary string    `json:"change_summary"`
	CreatedAt     time.Time `json:"created_at"`
}

type Taxonomy struct {
	ID          string      `json:"id"`
	Kind        string      `json:"kind"`
	Name        string      `json:"name"`
	Slug        string      `json:"slug"`
	ParentID    string      `json:"parent_id,omitempty"`
	Description string      `json:"description"`
	SortOrder   int         `json:"sort_order"`
	Count       int         `json:"count,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
	Children    []*Taxonomy `json:"children,omitempty"`
}

type Media struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	URL       string    `json:"url"`
	Mime      string    `json:"mime"`
	Size      int64     `json:"size"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	SHA256    string    `json:"sha256"`
	Alt       string    `json:"alt"`
	Folder    string    `json:"folder"`
	CreatedBy string    `json:"created_by,omitempty"`
	WebPURL   string    `json:"webp_url,omitempty"`
	ThumbURL  string    `json:"thumb_url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Comment struct {
	ID           string    `json:"id"`
	ContentID    string    `json:"content_id"`
	ParentID     string    `json:"parent_id,omitempty"`
	ParentAuthor string    `json:"parent_author,omitempty"`
	Author       string    `json:"author"`
	Email        string    `json:"email"`
	Body         string    `json:"body"`
	ImageURL     string    `json:"image_url,omitempty"`
	Status       string    `json:"status"`
	IP           string    `json:"ip,omitempty"`
	UA           string    `json:"ua,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	PostTitle    string    `json:"post_title,omitempty"`
	LikeCount    int       `json:"like_count,omitempty"`
}

type Audit struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id,omitempty"`
	Username   string    `json:"username"`
	Action     string    `json:"action"`
	ObjectType string    `json:"object_type"`
	ObjectID   string    `json:"object_id"`
	Detail     string    `json:"detail"`
	IP         string    `json:"ip"`
	UA         string    `json:"ua"`
	CreatedAt  time.Time `json:"created_at"`
}

type Job struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Payload   string    `json:"payload"`
	Status    string    `json:"status"`
	RunAt     time.Time `json:"run_at"`
	Attempts  int       `json:"attempts"`
	LastError string    `json:"last_error"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Plugin struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Manifest    string    `json:"manifest"`
	Dir         string    `json:"dir"`
	Enabled     bool      `json:"enabled"`
	Status      string    `json:"status"`
	Signature   string    `json:"signature"`
	Checksum    string    `json:"checksum"`
	LastError   string    `json:"last_error"`
	InstalledAt time.Time `json:"installed_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Description string    `json:"description,omitempty"`
	Author      string    `json:"author,omitempty"`
	Hooks       []string  `json:"hooks,omitempty"`
	Faults      int       `json:"faults,omitempty"`
}

type Session struct {
	ID        string
	UserID    string
	CSRF      string
	ExpiresAt time.Time
}

type Page[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}
