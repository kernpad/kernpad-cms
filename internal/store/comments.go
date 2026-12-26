package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"kernpad/internal/model"
)

func (s *Store) CreateComment(ctx context.Context, c *model.Comment) error {
	if c.ID == "" {
		c.ID = newID()
	}
	c.CreatedAt = time.Now().UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_comments(id,content_id,parent_id,author,email,body,image_url,status,ip,ua,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, c.ID, c.ContentID, nullStr(c.ParentID), c.Author, c.Email, c.Body, c.ImageURL, c.Status, c.IP, c.UA, FormatTime(c.CreatedAt))
	return err
}

func (s *Store) ListComments(ctx context.Context, status string, page, size int) ([]model.Comment, int, error) {
	where, args := "", []any{}
	if status != "" && status != "all" {
		where = " WHERE m.status=?"
		args = append(args, status)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_comments m`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size = normalizePage(page, size, 30)
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id,m.content_id,COALESCE(m.parent_id,''),m.author,m.email,m.body,COALESCE(m.image_url,''),m.status,m.ip,m.ua,m.created_at,
		COALESCE(c.title,''),COALESCE(p.author,'')
		FROM kp_comments m LEFT JOIN kp_content c ON c.id=m.content_id
		LEFT JOIN kp_comments p ON p.id=m.parent_id`+where+` ORDER BY m.created_at DESC LIMIT ? OFFSET ?`,
		append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.Comment
	for rows.Next() {
		var c model.Comment
		var created string
		if err := rows.Scan(&c.ID, &c.ContentID, &c.ParentID, &c.Author, &c.Email, &c.Body, &c.ImageURL, &c.Status, &c.IP, &c.UA, &created, &c.PostTitle, &c.ParentAuthor); err != nil {
			return nil, 0, err
		}
		c.CreatedAt = ParseTime(created)
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Store) ApprovedComments(ctx context.Context, contentID string) ([]model.Comment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id,c.content_id,COALESCE(c.parent_id,''),c.author,c.email,c.body,COALESCE(c.image_url,''),c.status,c.ip,c.ua,c.created_at,COALESCE(p.author,'')
		FROM kp_comments c LEFT JOIN kp_comments p ON p.id=c.parent_id
		WHERE c.content_id=? AND c.status='approved' ORDER BY c.created_at ASC`, contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Comment
	for rows.Next() {
		var c model.Comment
		var created string
		if err := rows.Scan(&c.ID, &c.ContentID, &c.ParentID, &c.Author, &c.Email, &c.Body, &c.ImageURL, &c.Status, &c.IP, &c.UA, &created, &c.ParentAuthor); err != nil {
			return nil, err
		}
		c.CreatedAt = ParseTime(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateCommentBody edits an existing comment (used by admin replies).
func (s *Store) UpdateCommentBody(ctx context.Context, id, body string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_comments SET body=? WHERE id=?`, body, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListReplies lists comments that have a parent (admin replies included).
func (s *Store) ListReplies(ctx context.Context, page, size int) ([]model.Comment, int, error) {
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_comments WHERE COALESCE(parent_id,'')<>''`).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, size = normalizePage(page, size, 30)
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id,m.content_id,COALESCE(m.parent_id,''),m.author,m.email,m.body,COALESCE(m.image_url,''),m.status,m.ip,m.ua,m.created_at,
		COALESCE(c.title,''),COALESCE(p.author,'')
		FROM kp_comments m LEFT JOIN kp_content c ON c.id=m.content_id
		LEFT JOIN kp_comments p ON p.id=m.parent_id
		WHERE COALESCE(m.parent_id,'')<>'' ORDER BY m.created_at DESC LIMIT ? OFFSET ?`,
		size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.Comment
	for rows.Next() {
		var c model.Comment
		var created string
		if err := rows.Scan(&c.ID, &c.ContentID, &c.ParentID, &c.Author, &c.Email, &c.Body, &c.ImageURL, &c.Status, &c.IP, &c.UA, &created, &c.PostTitle, &c.ParentAuthor); err != nil {
			return nil, 0, err
		}
		c.CreatedAt = ParseTime(created)
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Store) SetCommentStatus(ctx context.Context, id, status string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_comments SET status=? WHERE id=?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteComment(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM kp_comments WHERE id=?`, id)
	return err
}

func (s *Store) CountComments(ctx context.Context, status string) (int, error) {
	var n int
	q := `SELECT COUNT(*) FROM kp_comments`
	args := []any{}
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	err := s.DB.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func (s *Store) CountCommentsByContent(ctx context.Context, contentID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_comments WHERE content_id=? AND status='approved'`, contentID).Scan(&n)
	return n, err
}

// CommentByID loads one comment (used by moderation notifications).
func (s *Store) CommentByID(ctx context.Context, id string) (*model.Comment, error) {
	c := &model.Comment{}
	var created string
	err := s.DB.QueryRowContext(ctx, `SELECT id,content_id,COALESCE(parent_id,''),author,email,body,status,ip,ua,created_at
FROM kp_comments WHERE id=?`, id).Scan(&c.ID, &c.ContentID, &c.ParentID, &c.Author, &c.Email, &c.Body, &c.Status, &c.IP, &c.UA, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt = ParseTime(created)
	return c, nil
}
