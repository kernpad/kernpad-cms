package model

import (
	"encoding/json"
	"time"
)

// Reader is a front-end subscriber/member account (distinct from admin users).
type Reader struct {
	ID            string     `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	PasswordHash  string     `json:"-"`
	Plan          string     `json:"plan"` // free | member
	PlanExpires   *time.Time `json:"plan_expires_at,omitempty"`
	Status        string     `json:"status"`
	EmailVerified bool       `json:"email_verified"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// IsMember reports whether the reader currently has an active member plan.
func (r *Reader) IsMember() bool {
	if r == nil || r.Status != "active" || r.Plan != "member" {
		return false
	}
	if r.PlanExpires != nil && r.PlanExpires.Before(time.Now()) {
		return false
	}
	return true
}

// OAuthIdentity links an admin user to an external provider subject.
type OAuthIdentity struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Provider  string    `json:"provider"`
	Subject   string    `json:"subject"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// NewsletterSub is a newsletter subscription.
type NewsletterSub struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"` // pending | active | unsubscribed | bounced
	Token       string     `json:"-"`
	CreatedAt   time.Time  `json:"created_at"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	BouncedAt   *time.Time `json:"bounced_at,omitempty"`
}

// FieldDef describes one custom field on a content type or form.
type FieldDef struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text | textarea | number | url | email | select | checkbox | date
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"`
	Help     string   `json:"help,omitempty"`
}

// ContentType defines extra fields for content items.
type ContentType struct {
	ID        string          `json:"id"`
	Slug      string          `json:"slug"`
	Name      string          `json:"name"`
	Fields    json.RawMessage `json:"fields"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Form is a visitor-facing form definition.
type Form struct {
	ID          string          `json:"id"`
	Slug        string          `json:"slug"`
	Name        string          `json:"name"`
	Fields      json.RawMessage `json:"fields"`
	SuccessText string          `json:"success_text"`
	NotifyEmail string          `json:"notify_email"`
	RedirectURL string          `json:"redirect_url"`
	Enabled     bool            `json:"enabled"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// FormSubmission is a submitted form answer set.
type FormSubmission struct {
	ID        string          `json:"id"`
	FormID    string          `json:"form_id"`
	Data      json.RawMessage `json:"data"`
	IP        string          `json:"ip"`
	UserAgent string          `json:"user_agent"`
	CreatedAt time.Time       `json:"created_at"`
	ReadAt    *time.Time      `json:"read_at,omitempty"`
}

// ContentLock is a soft edit lock with expiry.
type ContentLock struct {
	ContentID string    `json:"content_id"`
	UserID    string    `json:"user_id"`
	UserName  string    `json:"user_name"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Webmention is a received (verified) webmention.
type Webmention struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	Target     string    `json:"target"`
	ContentID  string    `json:"content_id"`
	AuthorName string    `json:"author_name"`
	Excerpt    string    `json:"excerpt"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}
