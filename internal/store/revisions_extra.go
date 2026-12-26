package store

import (
	"context"

	"kernpad/internal/model"
)

// AddRevisionNote stores a snapshot revision with a summary (for example an
// editorial rejection note) without bumping the content version. The snapshot
// keeps the current body so the history can be restored if needed.
func (s *Store) AddRevisionNote(ctx context.Context, c *model.Content, authorID, note string) error {
	if c == nil {
		return nil
	}
	q := `INSERT INTO kp_revisions(id,content_id,version,title,content_raw,content_html,author_id,change_summary,created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`
	_, err := s.DB.ExecContext(ctx, q, newID(), c.ID, c.Version, c.Title, c.ContentRaw, c.ContentHTML, authorID, note, Now())
	return err
}
