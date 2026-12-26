package store

import (
	"context"
	"database/sql"
	"time"
)

// Notification is an in-app message shown in the admin bell. Notifications are
// per-user and cheap: they are not a queue, just a short activity feed.
type Notification struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Link      string    `json:"link"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) AddNotification(ctx context.Context, userID, kind, title, body, link string) error {
	if userID == "" {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_notifications(id,user_id,kind,title,body,link,created_at)
		VALUES(?,?,?,?,?,?,?)`, newID(), userID, kind, title, body, link, FormatTime(time.Now().UTC()))
	return err
}

// NotifyRoles writes one notification for every active user holding a role.
func (s *Store) NotifyRoles(ctx context.Context, roles []string, kind, title, body, link string) {
	if len(roles) == 0 {
		return
	}
	hasSuper := false
	for _, r := range roles {
		if r == "super_admin" {
			hasSuper = true
			break
		}
	}
	if !hasSuper {
		roles = append(append([]string{}, roles...), "super_admin")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM kp_users WHERE status='active' AND role IN (`+placeholders(len(roles))+`)`, toAnyStrings(roles)...)
	if err != nil {
		return
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		_ = s.AddNotification(ctx, id, kind, title, body, link)
	}
}

func (s *Store) ListNotifications(ctx context.Context, userID string, limit int) ([]Notification, int, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,kind,title,body,link,read_at,created_at FROM kp_notifications
		WHERE user_id=? ORDER BY created_at DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]Notification, 0, 8)
	for rows.Next() {
		var n Notification
		var read sql.NullString
		var created string
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Link, &read, &created); err != nil {
			return nil, 0, err
		}
		n.Read = read.String != ""
		n.CreatedAt = ParseTime(created)
		out = append(out, n)
	}
	var unread int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_notifications WHERE user_id=? AND read_at IS NULL`, userID).Scan(&unread)
	return out, unread, rows.Err()
}

func (s *Store) MarkNotificationRead(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_notifications SET read_at=? WHERE id=? AND user_id=? AND read_at IS NULL`, Now(), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MarkAllNotificationsRead(ctx context.Context, userID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_notifications SET read_at=? WHERE user_id=? AND read_at IS NULL`, Now(), userID)
	return err
}

// PruneNotifications drops notifications older than 60 days.
func (s *Store) PruneNotifications(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_notifications WHERE created_at < ?`, FormatTime(time.Now().UTC().Add(-60*24*time.Hour)))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
