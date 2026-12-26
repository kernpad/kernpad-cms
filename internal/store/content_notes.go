package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ContentNote is an internal collaboration comment attached to one piece of
// content. It is never exposed on the public site.
type ContentNote struct {
	ID        string    `json:"id"`
	ContentID string    `json:"content_id"`
	UserID    string    `json:"user_id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) ListContentNotes(ctx context.Context, contentID string) ([]ContentNote, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,content_id,user_id,author,body,created_at FROM kp_content_notes WHERE content_id=? ORDER BY created_at ASC, id ASC`, contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ContentNote, 0, 8)
	for rows.Next() {
		var n ContentNote
		var created string
		if err := rows.Scan(&n.ID, &n.ContentID, &n.UserID, &n.Author, &n.Body, &created); err != nil {
			return nil, err
		}
		n.CreatedAt = ParseTime(created)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) ContentNoteByID(ctx context.Context, id string) (*ContentNote, error) {
	var n ContentNote
	var created string
	err := s.DB.QueryRowContext(ctx, `SELECT id,content_id,user_id,author,body,created_at FROM kp_content_notes WHERE id=?`, id).
		Scan(&n.ID, &n.ContentID, &n.UserID, &n.Author, &n.Body, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	n.CreatedAt = ParseTime(created)
	return &n, nil
}

func (s *Store) AddContentNote(ctx context.Context, contentID, userID, author, body string) (*ContentNote, error) {
	n := &ContentNote{ID: newID(), ContentID: contentID, UserID: userID, Author: author, Body: body, CreatedAt: time.Now().UTC()}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO kp_content_notes(id,content_id,user_id,author,body,created_at) VALUES(?,?,?,?,?,?)`,
		n.ID, n.ContentID, n.UserID, n.Author, n.Body, FormatTime(n.CreatedAt)); err != nil {
		return nil, err
	}
	return n, nil
}

func (s *Store) DeleteContentNote(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM kp_content_notes WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
