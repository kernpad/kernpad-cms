package store

import (
	"context"
	"time"
)

// RemoveContentTags detaches the given tag taxonomies from one content item.
func (s *Store) RemoveContentTags(ctx context.Context, contentID string, tagIDs []string) error {
	for _, id := range tagIDs {
		if id == "" {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM kp_content_taxonomy
			WHERE content_id=? AND taxonomy_id=? AND taxonomy_id IN (SELECT id FROM kp_taxonomy WHERE kind='tag')`,
			contentID, id); err != nil {
			return err
		}
	}
	return nil
}

// PurgeTrash permanently removes trashed content. When before is nil every
// trash item is purged; otherwise only items deleted before that instant are
// removed. Each item goes through PurgeContent so comments, revisions, search
// rows, taxonomy links, reviews and locks are cleaned together.
func (s *Store) PurgeTrash(ctx context.Context, before *time.Time) ([]string, error) {
	q := `SELECT id FROM kp_content WHERE status='trash' AND deleted_at IS NOT NULL`
	var args []any
	if before != nil {
		q += ` AND deleted_at < ?`
		args = append(args, FormatTime(*before))
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := s.PurgeContent(ctx, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}
