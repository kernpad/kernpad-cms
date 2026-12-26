package model

import "time"

// CommentReport is a reader-submitted abuse report for one comment.
type CommentReport struct {
	ID            string     `json:"id"`
	CommentID     string     `json:"comment_id"`
	Reason        string     `json:"reason"`
	Status        string     `json:"status"`
	IPHash        string     `json:"-"`
	CreatedAt     time.Time  `json:"created_at"`
	HandledAt     *time.Time `json:"handled_at,omitempty"`
	HandledBy     string     `json:"handled_by,omitempty"`
	CommentAuthor string     `json:"comment_author"`
	CommentBody   string     `json:"comment_body"`
	CommentStatus string     `json:"comment_status"`
	ContentTitle  string     `json:"content_title"`
}
