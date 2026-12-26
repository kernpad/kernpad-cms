package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"strings"
	"time"
)

// CommentSubscriber is one confirmed email subscription for a content item.
type CommentSubscriber struct {
	Email string `json:"email"`
	Token string `json:"token"`
}

// SubscribeComment records an email for "notify me about new comments" on a
// content item. Repeated submits return the existing token so the
// unsubscribe link stays stable.
func (s *Store) SubscribeComment(ctx context.Context, contentID, email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var token string
	err := s.DB.QueryRowContext(ctx, "SELECT token FROM kp_comment_subs WHERE content_id=? AND email=?", contentID, email).Scan(&token)
	if err == nil {
		return token, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token = hex.EncodeToString(buf)
	_, err = s.DB.ExecContext(ctx, "INSERT INTO kp_comment_subs(id,content_id,email,token,created_at) VALUES(?,?,?,?,?)",
		newID(), contentID, email, token, FormatTime(time.Now().UTC()))
	if err != nil {
		// Concurrent insert: return the winning token.
		if e2 := s.DB.QueryRowContext(ctx, "SELECT token FROM kp_comment_subs WHERE content_id=? AND email=?", contentID, email).Scan(&token); e2 == nil {
			return token, nil
		}
		return "", err
	}
	return token, nil
}

// ListCommentSubscribers returns all subscribers for a content item.
func (s *Store) ListCommentSubscribers(ctx context.Context, contentID string) ([]CommentSubscriber, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT email, token FROM kp_comment_subs WHERE content_id=? ORDER BY created_at", contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommentSubscriber
	for rows.Next() {
		var sub CommentSubscriber
		if err := rows.Scan(&sub.Email, &sub.Token); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// UnsubscribeComment deletes a subscription by its token and returns the
// content id it belonged to (empty when the token is unknown).
func (s *Store) UnsubscribeComment(ctx context.Context, token string) (string, error) {
	var contentID string
	err := s.DB.QueryRowContext(ctx, "SELECT content_id FROM kp_comment_subs WHERE token=?", token).Scan(&contentID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, "DELETE FROM kp_comment_subs WHERE token=?", token)
	return contentID, err
}

// UserIDsByUsername maps usernames to active user ids (case-insensitive).
func (s *Store) UserIDsByUsername(ctx context.Context, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(names))
	for _, n := range names {
		args = append(args, strings.ToLower(n))
	}
	q := "SELECT id, LOWER(username) FROM kp_users WHERE status='active' AND LOWER(username) IN (" + placeholders(len(names)) + ")"
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[name] = id
	}
	return out, rows.Err()
}
